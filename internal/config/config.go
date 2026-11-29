// Package config reads the application's key=value configuration.
//
// The Play app read conf/application.conf through Play.configuration.getProperty(...). That file is
// deliberately untracked (it carries the dev secret key and openttd.password), so the Go binary reads
// its own file with the same key names — conf/strategyboard.conf locally, /etc/strategyboard.conf in
// deployment — and honours the same precedence Play does:
//
//   - plain lines:            key = value
//   - framework-id lines:     %test.key = value   (applied only when the framework id is "test")
//   - environment overrides:  SB_<KEY> with '.' mapped to '_' wins over the file
//
// The framework id comes from STRATEGYBOARD_FRAMEWORK_ID (dev / test / prod), defaulting to "dev", so
// Go tests can reuse Play's %test.* keys (the anonymous row, the test attachment dir).
package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Defaults reproduce the values Play falls back to in the code (getProperty(key, default)).
const (
	defaultAppName         = "StrategyBoard"
	defaultPort            = 9000
	defaultPageSize        = 10
	defaultAttachmentsPath = "/home/eric/www/upload"
	defaultFrameworkID     = "dev"
	defaultMailFrom        = "root@strategyboard.net"
	defaultMailFromName    = "Strategy Board Notifier"
	defaultReplyToName     = "Do not reply"
	defaultDBPoolSize      = 30
	defaultSessionName     = "strategyboard_session"
	defaultCrudPageSize    = 30
	defaultRememberMeDays  = 30
	defaultAdminPortBase   = 3977
	empty                  = ""
)

// Config is everything the handlers and the robot supervisor need.
type Config struct {
	FrameworkID string

	ApplicationName string
	Secret          string
	Port            int

	// AnonymousEmail is the address of the anonymous row. Production leaves it empty, which is why
	// anonymous visitors only reach the pages their group's Permission row grants.
	AnonymousEmail string

	// PageSize is forum.pageSize: 10 posts, topics, users, messages per page everywhere.
	PageSize int

	// AttachmentsPath is forum.attachments.path, the dir holding uploaded files.
	AttachmentsPath string

	// OpenttdPassword is the admin password of the dedicated servers (was openttd.password).
	OpenttdPassword string

	// AdminPortBase is the first of the five admin ports the robot connects to: 3977 in production,
	// with +100 per entry (Artic 3977, Desertic 4077, HighSpeed 4177, Steam 4277, Toyland 4377). Staging
	// sets 4977 so the Go robot never opens a port Play's robot still holds before the cutover.
	AdminPortBase int

	// DB is the connection string: Play's mysql://user:pass@host/database, or a Go DSN.
	DB         string
	DBPoolSize int

	// MailSMTP is mail.smtp: "mock" keeps messages in memory (dev/test), anything else is an
	// SMTP host:port.
	MailSMTP     string
	MailFrom     string
	MailFromName string
	ReplyToName  string

	// SessionName is the cookie name. Play's PLAY_SESSION cookie is not reusable here: the Go
	// session is signed with gorilla/securecookie using Secret, and every Play session is dropped
	// at the cutover.
	SessionName string

	// CrudPageSize is crud.pageSize, the page size of the /admin lists.
	CrudPageSize int

	// RememberMeDays is secure.rememberme.duration: how long a rememberme cookie stays valid.
	RememberMeDays int

	// Now pins the clock the app reads, as an RFC3339 instant. It is a gate knob (SB_NOW), not a Play key:
	// the leaderboard windows are [now - 1 month, now), so replaying a golden captured at an instant needs
	// that instant, not whatever the wall clock says afterwards. Empty means the real clock, and a value
	// that does not parse is ignored rather than fatal: a mistyped knob must not take a gate down.
	Now string
}

// Load reads a configuration file, applies the framework id's keys, then the environment.
// A missing file is not an error: the defaults plus environment variables still describe an
// anonymous, dev-mode server.
func Load(path, frameworkID string) (Config, error) {
	values := map[string]string{}
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			if !os.IsNotExist(err) {
				return Config{}, fmt.Errorf("config: read %s: %w", path, err)
			}
		} else {
			for _, line := range strings.Split(string(data), "\n") {
				k, v, ok := splitLine(line)
				if !ok {
					continue
				}
				id, key, ok := qualified(k)
				if !ok {
					continue // a %id.key line for another framework id
				}
				if id != "" && id != frameworkID {
					continue
				}
				values[key] = v
			}
		}
	}

	c := Config{
		FrameworkID:     frameworkID,
		ApplicationName: defaultAppName,
		Port:            defaultPort,
		AnonymousEmail:  empty,
		PageSize:        defaultPageSize,
		AttachmentsPath: defaultAttachmentsPath,
		MailSMTP:        "mock",
		MailFrom:        defaultMailFrom,
		MailFromName:    defaultMailFromName,
		ReplyToName:     defaultReplyToName,
		DBPoolSize:      defaultDBPoolSize,
		SessionName:     defaultSessionName,
		CrudPageSize:    defaultCrudPageSize,
		RememberMeDays:  defaultRememberMeDays,
		AdminPortBase:   defaultAdminPortBase,
	}
	if frameworkID == "" {
		c.FrameworkID = defaultFrameworkID
	}
	for key, v := range values {
		c.apply(key, v)
	}
	for key, v := range envOverrides() {
		c.apply(key, v)
	}
	if c.Secret == "" {
		return Config{}, fmt.Errorf("config: application.secret is required (it signs sessions)")
	}
	if c.DB == "" {
		return Config{}, fmt.Errorf("config: db is required")
	}
	return c, nil
}

func (c *Config) apply(key, value string) {
	switch key {
	case "application.name":
		c.ApplicationName = value
	case "application.secret":
		c.Secret = value
	case "http.port":
		if n, err := strconv.Atoi(value); err == nil {
			c.Port = n
		}
	case "anonymous.email":
		c.AnonymousEmail = value
	case "forum.pageSize":
		if n, err := strconv.Atoi(value); err == nil {
			c.PageSize = n
		}
	case "forum.attachments.path":
		c.AttachmentsPath = value
	case "openttd.password":
		c.OpenttdPassword = value
	case "openttd.adminport.base":
		if n, err := strconv.Atoi(value); err == nil {
			c.AdminPortBase = n
		}
	case "db":
		c.DB = value
	case "db.pool.maxSize":
		if n, err := strconv.Atoi(value); err == nil {
			c.DBPoolSize = n
		}
	case "mail.smtp":
		c.MailSMTP = value
	case "mail.from":
		c.MailFrom = value
	case "mail.from.name":
		c.MailFromName = value
	case "mail.replyTo.name":
		c.ReplyToName = value
	case "session.name":
		c.SessionName = value
	case "crud.pageSize":
		if n, err := strconv.Atoi(value); err == nil {
			c.CrudPageSize = n
		}
	case "secure.rememberme.duration":
		if n, err := strconv.Atoi(value); err == nil {
			c.RememberMeDays = n
		}
	case "now":
		c.Now = value
	}
}

func envOverrides() map[string]string {
	out := map[string]string{}
	for _, kv := range os.Environ() {
		k, v, found := strings.Cut(kv, "=")
		if !found || !strings.HasPrefix(k, "SB_") {
			continue
		}
		key := strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(k, "SB_"), "_", "."))
		out[key] = v
	}
	return out
}

// splitLine drops comments (Play uses # and ~) and returns the key and value of a key=value line.
func splitLine(line string) (key, value string, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" || line[0] == '#' || line[0] == '~' || line[0] == ';' {
		return "", "", false
	}
	key, value, ok = strings.Cut(line, "=")
	if !ok {
		return "", "", false
	}
	return strings.TrimSpace(key), strings.TrimSpace(value), true
}

// qualified splits "%test.db" into ("test", "db") and "db" into ("", "db").
func qualified(key string) (id, name string, ok bool) {
	if key == "" {
		return "", "", false
	}
	if !strings.HasPrefix(key, "%") {
		return "", key, true
	}
	id, name, ok = strings.Cut(key[1:], ".")
	if !ok || id == "" || name == "" {
		return "", "", false
	}
	return id, name, true
}

// Clock returns the function the application reads the time with: the pinned instant when Now parses,
// the real clock otherwise. Play has no such knob - it calls System.currentTimeMillis() - so this exists
// only so a gate can replay an oracle captured at a known instant.
func (c Config) Clock() func() time.Time {
	if instant, err := time.Parse(time.RFC3339, c.Now); err == nil {
		return func() time.Time { return instant }
	}
	return time.Now
}

// DSN is the go-sql-driver connection string for DB. Play's mysql://user:pass@host/database form is
// translated; anything else is passed through as a DSN.
//
// parseTime is what makes the second-precision datetime columns arrive as time.Time, loc=Local keeps
// them in the server's timezone (MariaDB stores no zone), and charset=utf8mb4 reads the legacy utf8mb3
// rows as the same text.
func (c Config) DSN() (string, error) {
	if !strings.HasPrefix(c.DB, "mysql://") {
		return c.DB, nil
	}
	u, err := url.Parse(c.DB)
	if err != nil {
		return "", fmt.Errorf("config: db %q: %w", c.DB, err)
	}
	if u.Scheme != "mysql" || u.Host == "" || u.Path == "" || u.Path == "/" {
		return "", fmt.Errorf("config: db %q: expected mysql://user:pass@host/database", c.DB)
	}
	user := u.User.Username()
	pass, _ := u.User.Password()
	host := u.Host
	if u.Port() == "" {
		host = u.Hostname()
	}
	return fmt.Sprintf("%s:%s@tcp(%s)/%s%s", user, pass, host, strings.TrimPrefix(u.Path, "/"),
		"?parseTime=true&charset=utf8mb4&loc=Local&timeout=5s&readTimeout=15s&writeTimeout=15s"), nil
}
