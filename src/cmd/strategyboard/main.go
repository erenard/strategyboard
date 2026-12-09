// src/cmd/strategyboard is the whole application: one binary that reads the configuration, opens MariaDB,
// serves the routes of conf/routes (src/webserver), and holds the OpenTTD robot supervisor in
// process (plan decision D-12, so no Java sidecar). The request pipeline, the CRUD module and the
// catch-all live in src/webserver, which is what the ported test suites drive through httptest.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"gorm.io/gorm"

	"com.openttd/util"

	"strategyboard/src/cache"
	"strategyboard/src/captcha"
	"strategyboard/src/config"
	"strategyboard/src/db"
	"strategyboard/src/mail"
	"strategyboard/src/models"
	"strategyboard/src/queries"
	"strategyboard/src/robot"
	"strategyboard/src/web"
	"strategyboard/src/webserver"
)

func main() {
	confPath := flag.String("conf", defaultConfPath(), "key=value configuration file (Play's key names)")
	frameworkID := flag.String("framework-id", os.Getenv("STRATEGYBOARD_FRAMEWORK_ID"),
		"framework id: selects the %test.* keys, like Play's application.mode")
	port := flag.Int("port", 0, "override http.port")
	flag.Parse()

	cfg, err := config.Load(*confPath, *frameworkID)
	if err != nil {
		log.Fatalf("strategyboard: %v", err)
	}
	if *port > 0 {
		cfg.Port = *port
	}

	// The robot's logger threshold is log.level: production reads those lines from journald next to the
	// gameservers' own output, so diagnosing a game that did not restart has to be possible without
	// rebuilding the binary. An unrecognised value keeps the library's INFO default rather than turning
	// the logging off.
	if cfg.LogLevel != "" {
		if level, ok := util.LevelOf(cfg.LogLevel); ok {
			util.SetLevel(level)
			log.Printf("strategyboard: robot log level %s", strings.ToLower(cfg.LogLevel))
		} else {
			log.Printf("strategyboard: unrecognised log.level %q, keeping INFO", cfg.LogLevel)
		}
	}

	g, err := db.Open(cfg)
	if err != nil {
		log.Fatalf("strategyboard: %v", err)
	}
	if fingerprint, err := db.SchemaFingerprint(context.Background(), g); err != nil {
		log.Printf("strategyboard: schema check: %v", err)
	} else {
		log.Printf("strategyboard: schema %s", fingerprint)
	}

	supervisor, services := wired(cfg, g)
	if cfg.Autostart {
		started := supervisor.StartupAll()
		supervisor.Watchdog(cfg.WatchdogInterval)
		log.Printf("strategyboard: robots started on %s (%d scenarios, watchdog %s)",
			portList(started), len(started), cfg.WatchdogInterval)
	}
	server := webserver.New(cfg, g, services)

	httpServer := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           server.Echo,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		log.Printf("strategyboard: listening on %s (%s, framework id %s)", httpServer.Addr, cfg.ApplicationName, cfg.FrameworkID)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("strategyboard: serve: %v", err)
		}
	}()
	<-stop

	log.Printf("strategyboard: shutting down")
	// The robots hold TCP connections to the dedicated servers: closing them first keeps the process
	// from waiting on a listener the gameserver never disconnects from.
	supervisor.Stop()
	// An ended game's saveGame() runs on the robot's own goroutine and may still be between the PlayedGame
	// row and its score rows; Play's JVM exit rolled that transaction back, Go must finish it.
	if !supervisor.AwaitPendingWrites(5 * time.Second) {
		log.Printf("strategyboard: an in-flight saveGame did not finish within 5s")
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("strategyboard: shutdown: %v", err)
	}
}

// wired is the dependency set the pipeline reads: the supervisor on the gameserver ports the
// configuration names, and the services Play reached through statics.
func wired(cfg config.Config, g *gorm.DB) (*robot.Supervisor, web.Services) {
	// The admin ports come from the configuration: production 3977..4377, staging 4977..5377 so the Go
	// robot never opens a port Play's robot still holds (Phase 5 step 5).
	robot.SetAdminPortBase(cfg.AdminPortBase)
	supervisor := robot.NewSupervisor(cfg.OpenttdPassword, queries.New(g))
	return supervisor, web.Services{
		Cache:   cache.New(),
		Captcha: captcha.New(),
		Mail:    mail.New(mailSender(cfg), cfg.MailFrom, cfg.MailFromName, cfg.MailFrom, cfg.ReplyToName),
		Robot:   supervisor,
	}
}

// portList names the scenarios and admin ports StartupAll opened: "Artic 3977, Desertic 4077, ...", which
// is the line an operator reads to know which gameservers the robot is reaching for.
func portList(started []robot.RobotConfiguration) string {
	names := make([]string, 0, len(started))
	for _, c := range started {
		names = append(names, fmt.Sprintf("%s %d", models.ScenarioID(c.ScenarioID).Name(), c.AdminPort))
	}
	return strings.Join(names, ", ")
}

// defaultConfPath is /etc/strategyboard.conf in deployment, conf/strategyboard.conf locally. SB_CONFIG
// names the file explicitly.
func defaultConfPath() string {
	if value := os.Getenv("SB_CONFIG"); value != "" {
		return value
	}
	if _, err := os.Stat("/etc/strategyboard.conf"); err == nil {
		return "/etc/strategyboard.conf"
	}
	return "conf/strategyboard.conf"
}

// mailSender picks the transport mail.provider names. mock keeps the two notifications in memory, smtp uses
// the host mail.smtp names (credentials from SB_MAIL_USER / SB_MAIL_PASSWORD, loopback only), and resend is
// production: one HTTPS POST per mail, keyed by mail.api.key.
func mailSender(cfg config.Config) mail.Sender {
	switch cfg.MailProvider {
	case "resend":
		return mail.Resend{APIKey: cfg.MailAPIKey}
	case "smtp":
		host, port := cfg.MailSMTP, 25
		if before, after, ok := strings.Cut(cfg.MailSMTP, ":"); ok {
			host, port = before, atoi(after, 25)
		}
		return mail.SMTP{Host: host, Port: port, User: os.Getenv("SB_MAIL_USER"), Password: os.Getenv("SB_MAIL_PASSWORD")}
	default:
		return mail.NewMock()
	}
}

func atoi(value string, fallback int) int {
	n := 0
	for _, c := range value {
		if c < '0' || c > '9' {
			return fallback
		}
		n = n*10 + int(c-'0')
	}
	if n == 0 {
		return fallback
	}
	return n
}
