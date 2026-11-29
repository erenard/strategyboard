// Package dbtest is the harness the ported Play suites run against (migration plan, Phase 7): a scratch
// database holding the production schema rebuilt in milliseconds, and the fixture rows of test/data.yml
// and its four extra files loaded with Play's id assignment.
//
// Play's fixtures work like this: Fixtures.deleteDatabase() truncates every table, so the auto increment
// restarts, and Fixtures.loadModels() inserts the entries of test/data.yml in the order they appear, so
// ids are per table and predictable - Admin is always 1, Bob 3, the scenarios 1..5. Every suite re-seeds
// in its @Before method, and the suites that need more rows load a second file whose counters continue
// from the first. Reset + Load reproduces exactly that, so assertions can pin ids the same way.
//
// The schema is schema.sql, extracted from the production dump without its rows: no dump file, no Play,
// and no jpa.ddl. MariaDB does not let the play user create a database, so the scratch database must
// exist once per machine; Open says which command to run.
//
// Every package that uses it shares the one database, so the test binaries must not run at the same time
// (make test passes -p 1): Reset drops and recreates the tables, which lands on the suite that is
// mid-Load in another process.
package dbtest

import (
	_ "embed"
	"fmt"
	"os"
	"strings"
	"testing"

	"gorm.io/gorm"

	"strategyboard/internal/config"
	"strategyboard/internal/db"
)

//go:embed schema.sql
var schemaSQL string

// Env is the knob naming the scratch database. It carries a name, not a DSN: SB_<KEY> overrides must be
// whole values (AGENTS.md), and a bare database name is never a valid URL.
const Env = "SB_TEST_DB"

// DefaultDB is the scratch database a machine needs once:
//
//	sudo mariadb --socket=/var/run/mariadb/mariadb.sock \
//	  -e "create database www_test character set utf8mb4; grant all privileges on www_test.* to 'play'@'localhost'; flush privileges"
const DefaultDB = "www_test"

// Secret is the dev secret key the fixtures sign cookies with. Play's test mode used whatever
// application.secret conf/application.conf holds; the ported suites pin this one so a cookie a test
// issues verifies in the same process.
const Secret = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// Password is every fixture account's password: test/data.yml stores the hexMD5 of "secret"
// (5ebe2294ecd0e0f08eab7690d2a6ee69), which is what login() sends.
const Password = "secret"

// Config is the test-mode configuration: Play's %test.* keys, the scratch database, and an attachments
// directory of the test's own so nothing lands in /home/eric/www/upload.
func Config(t *testing.T, attachmentsDir string) config.Config {
	t.Helper()
	name := os.Getenv(Env)
	if name == "" {
		name = DefaultDB
	}
	return config.Config{
		FrameworkID:     "test",
		ApplicationName: "StrategyBoard",
		Secret:          Secret,
		Port:            0, // httptest binds its own port
		AnonymousEmail:  "anonymous@domain.com",
		PageSize:        10,
		AttachmentsPath: attachmentsDir,
		OpenttdPassword: "test",
		AdminPortBase:   4977,
		DB:              fmt.Sprintf("mysql://play:play@localhost/%s", name),
		DBPoolSize:      5,
		MailSMTP:        "mock",
		MailFrom:        "root@strategyboard.net",
		MailFromName:    "Strategy Board Notifier",
		ReplyToName:     "Do not reply",
		SessionName:     "strategyboard_session",
		CrudPageSize:    30,
		RememberMeDays:  30,
	}
}

// Open connects to the scratch database. It does not create it: the play user has no CREATE DATABASE
// privilege, so a machine sets it up once (see DefaultDB).
func Open(t *testing.T, cfg config.Config) *gorm.DB {
	t.Helper()
	g, err := db.Open(cfg)
	if err != nil {
		t.Fatalf("dbtest: %v\nThe scratch database must exist first:\n  sudo mariadb --socket=/var/run/mariadb/mariadb.sock "+
			"-e \"create database %s character set utf8mb4; grant all privileges on %s.* to 'play'@'localhost'; flush privileges\"",
			err, strings.TrimPrefix(cfg.DB, "mysql://play:play@localhost/"), strings.TrimPrefix(cfg.DB, "mysql://play:play@localhost/"))
	}
	// Every harness opens its own handle, and database/sql keeps a connection per idle handle: without
	// this the suite runs against a MariaDB holding one connection per test and raises Error 1040. Cleanup
	// registered here runs after the harness's own, so the server and the robot are stopped first.
	t.Cleanup(func() {
		sqlDB, err := g.DB()
		if err != nil {
			t.Errorf("dbtest: handle of %s: %v", cfg.DB, err)
			return
		}
		if err := sqlDB.Close(); err != nil {
			t.Errorf("dbtest: close %s: %v", cfg.DB, err)
		}
	})
	return g
}

// Reset drops and recreates every table, which is Fixtures.deleteDatabase(): the auto increment restarts,
// so the ids the next Load assigns are the ones the assertions pin.
func Reset(t *testing.T, g *gorm.DB) {
	t.Helper()
	for _, stmt := range statements(schemaSQL) {
		if err := g.Exec(stmt).Error; err != nil {
			t.Fatalf("dbtest: schema: %v\nstatement: %s", err, firstLine(stmt))
		}
	}
}

// statements splits schema.sql into executable statements: comments and blank lines are dropped, and a
// line ending in ';' closes the statement it belongs to.
func statements(sql string) []string {
	var out []string
	var buf []string
	for _, line := range strings.Split(sql, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "--") {
			continue
		}
		if strings.HasSuffix(line, ";") {
			buf = append(buf, strings.TrimSuffix(line, ";"))
			out = append(out, strings.Join(buf, "\n"))
			buf = nil
			continue
		}
		buf = append(buf, line)
	}
	if len(buf) > 0 {
		out = append(out, strings.Join(buf, "\n"))
	}
	return out
}

func firstLine(stmt string) string {
	if before, _, ok := strings.Cut(stmt, "\n"); ok {
		return before
	}
	return stmt
}
