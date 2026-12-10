// The logger shim, including the two things this repository added to it: a
// timestamp on every line, and LevelOf for the level a configuration names. See
// openttd-admin/UPSTREAM.md.

package util_test

import "os"
import "strings"
import "testing"
import "time"

import "openttd-admin/util"

// capture points the shim at a file for the duration of a test and puts the
// threshold and the output back afterwards, like demo_test.go's LogCapture.
func capture(t *testing.T, level util.Level) string {
	var file, fileError = os.CreateTemp("", "openttd-log-test")
	if fileError != nil {
		t.Fatalf("cannot open the capture file: %s", fileError)
	}
	var previous, previousLevel = util.GetOutput(), util.GetThreshold()
	util.SetOutput(file)
	util.SetLevel(level)
	t.Cleanup(func() {
		util.SetOutput(previous)
		util.SetLevel(previousLevel)
		// The capture is thrown away, so neither the close nor the removal has a
		// caller to report a failure to.
		_ = file.Close()
		_ = os.Remove(file.Name())
	})
	return file.Name()
}

// logged is everything the shim wrote so far.
func logged(t *testing.T, path string) string {
	var bytes, readError = os.ReadFile(path)
	if readError != nil {
		t.Fatalf("reading the capture file: %s", readError)
	}
	return string(bytes)
}

// Every line carries a timestamp, so "when did the game restart?" is answerable
// from journald beside the gameserver's own lines.
func TestEveryLineCarriesATimestamp(t *testing.T) {
	var path = capture(t, util.INFO)
	util.GetLogger("TimerObjective").Info("Game over at 1 January 1962")

	var text = logged(t, path)
	var line = strings.TrimRight(text, "\n")
	if strings.Count(line, "\n") != 0 {
		t.Fatalf("expected one line, got:\n%s", text)
	}
	var stamp = strings.SplitN(line, " ", 2)[0]
	var when, parseError = time.Parse("2006-01-02T15:04:05.000Z07:00", stamp)
	if parseError != nil {
		t.Errorf("the line does not start with a timestamp of that shape: %s", line)
	} else if time.Since(when) < 0 || time.Since(when) > time.Minute {
		t.Errorf("the stamp %s is not the moment the line was written", stamp)
	}
	if !strings.HasSuffix(line, " INFO TimerObjective: Game over at 1 January 1962") {
		t.Errorf("the level and the name prefix are not the Java shim's: %s", line)
	}
}

// The threshold gates the lines the same way log4j does: a debug line is
// invisible at INFO, and OFF silences everything.
func TestThresholdGatesTheLines(t *testing.T) {
	var path = capture(t, util.WARN)
	var log = util.GetLogger("NetworkAdmin")
	log.Trace("connecting...")
	log.Debug("Rcv ADMIN_PACKET_SERVER_WELCOME")
	log.Info("Scenario 3 started on port 3977")
	log.Warn("Sender stuck on port 3977")
	log.Error("Connection lost, received data length: 0")

	var text = logged(t, path)
	if strings.Contains(text, "connecting...") || strings.Contains(text, "Rcv ") ||
		strings.Contains(text, "Scenario 3 started") {
		t.Errorf("WARN let a trace, debug or info line through:\n%s", text)
	}
	if !strings.Contains(text, "WARN NetworkAdmin: Sender stuck on port 3977") ||
		!strings.Contains(text, "ERROR NetworkAdmin: Connection lost") {
		t.Errorf("WARN silenced a line it should have printed:\n%s", text)
	}

	path = capture(t, util.OFF)
	log.Info("nothing at all")
	if logged(t, path) != "" {
		t.Errorf("OFF still printed:\n%s", logged(t, path))
	}
}

// LevelOf reads the level a configuration names. An unknown name is reported as
// such rather than answered as OFF, which would turn the logging off silently.
func TestLevelOfParsesTheNames(t *testing.T) {
	var cases = []struct {
		name     string
		level    util.Level
		accepted bool
	}{
		{"trace", util.TRACE, true},
		{"DEBUG", util.DEBUG, true},
		{" info ", util.INFO, true},
		{"warn", util.WARN, true},
		{"Error", util.ERROR, true},
		{"off", util.OFF, true},
		{"", util.INFO, false},
		{"verbose", util.INFO, false},
		{"INF0", util.INFO, false},
	}
	for _, c := range cases {
		var level, ok = util.LevelOf(c.name)
		if level != c.level || ok != c.accepted {
			t.Errorf("LevelOf(%q) = (%v, %v), expected (%v, %v)", c.name, level, ok, c.level, c.accepted)
		}
	}
}
