// The automatic connection's configuration keys: openttd.autostart and openttd.watchdog.interval. Both are
// Go-only — Play had no auto-start hook, and OpenttdAdminHandler connected only from
// openttd.Openttd.start() — so the defaults and the overrides are pinned here rather than by a golden.
package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeConf(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "strategyboard.conf")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("writing the config: %v", err)
	}
	return path
}

func load(t *testing.T, body string, frameworkID string) Config {
	t.Helper()
	cfg, err := Load(writeConf(t, body), frameworkID)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	return cfg
}

// baseConf carries the two keys Load refuses without.
const baseConf = "application.secret=deadbeef\ndb=mysql://play:play@localhost/www\n"

func TestAutostartDefaultsOff(t *testing.T) {
	cfg := load(t, baseConf, "dev")
	if cfg.Autostart {
		t.Errorf("openttd.autostart defaults to on; the deployment config turns it on, the default stays off")
	}
	if cfg.WatchdogInterval != 30*time.Second {
		t.Errorf("openttd.watchdog.interval defaults to %v, expected 30s", cfg.WatchdogInterval)
	}
	// An absent key line is not a way to turn it on either.
	if load(t, baseConf+"openttd.password=x\n", "dev").Autostart {
		t.Errorf("a config without the key connects automatically")
	}
}

func TestAutostartKeyAndOverrides(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		env  string
		want bool
	}{
		{name: "key on", body: baseConf + "openttd.autostart=true\n", want: true},
		{name: "key on as 1", body: baseConf + "openttd.autostart=1\n", want: true},
		{name: "key off", body: baseConf + "openttd.autostart=false\n", want: false},
		{name: "environment wins", body: baseConf + "openttd.autostart=false\n", env: "true", want: true},
		{name: "environment off", body: baseConf + "openttd.autostart=true\n", env: "false", want: false},
		// A value that is not a bool must not decide anything: the default stays, and the gate still starts.
		{name: "garbage ignored", body: baseConf + "openttd.autostart=yes-maybe\n", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.env != "" {
				t.Setenv("SB_OPENTTD_AUTOSTART", tc.env)
			}
			if got := load(t, tc.body, "dev").Autostart; got != tc.want {
				t.Errorf("Autostart = %v, expected %v", got, tc.want)
			}
		})
	}
}

func TestWatchdogInterval(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want time.Duration
	}{
		{name: "seconds", body: baseConf + "openttd.watchdog.interval=5\n", want: 5 * time.Second},
		{name: "zero means no watchdog", body: baseConf + "openttd.watchdog.interval=0\n", want: 0},
		{name: "negative means no watchdog", body: baseConf + "openttd.watchdog.interval=-10\n", want: 0},
		{name: "garbage ignored", body: baseConf + "openttd.watchdog.interval=soon\n", want: 30 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := load(t, tc.body, "dev").WatchdogInterval; got != tc.want {
				t.Errorf("WatchdogInterval = %v, expected %v", got, tc.want)
			}
		})
	}
}

// The test framework id keeps the automatic connection off: the fixture suites have no gameserver, and a
// robot retrying five refused ports would log every 5 s for nothing.
func TestTestFrameworkIdLeavesAutostartOff(t *testing.T) {
	cfg := load(t, baseConf+"openttd.autostart=true\n%test.openttd.autostart=false\n", "test")
	if cfg.Autostart {
		t.Errorf("framework id test still autostarts: %v", cfg.Autostart)
	}
	if load(t, baseConf+"openttd.autostart=true\n%prod.openttd.autostart=false\n", "test").Autostart != true {
		t.Errorf("a %%prod key applied to the test framework id")
	}
}
