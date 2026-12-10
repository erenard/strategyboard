// Log is the port's stand-in for slf4j's Logger. The Java code logs through
// LoggerFactory.getLogger(Class) and the embedding apps configure the backend
// in log4j.xml; every call site passes an already concatenated message, so the
// shim only needs levels and a name prefix. Output goes to stderr, like log4j's
// default in the demos.
//
// DEVIATION FROM JAVA: every line carries a timestamp. log4j's pattern has one,
// and production reads these lines from journald next to the gameserver's own
// output, where the moment a game ended or restarted is the question the log
// has to answer. The Java shim's lines had none.

package util

import "fmt"
import "os"
import "strings"
import "time"

type Level int

const (
	TRACE Level = 0
	DEBUG Level = 1
	INFO  Level = 2
	WARN  Level = 3
	ERROR Level = 4
	OFF   Level = 5
)

// threshold is the most verbose level that gets printed. The Java apps set the
// equivalent in log4j.xml; INFO matches what the demos and tests show.
var threshold = INFO

// output is where the lines go. Java's log4j backend is configured by the
// embedding app; the port writes to stderr, and SetOutput lets a test - or the
// demo - capture them instead.
var output = os.Stderr

func SetLevel(level Level) {
	threshold = level
}

func GetThreshold() Level {
	return threshold
}

// LevelOf is the level a configuration names: "trace", "debug", "info", "warn",
// "error", "off", case insensitive. ok is false for anything else, so a
// mistyped log.level keeps the threshold the process was started with instead of
// silently turning the logging off.
func LevelOf(name string) (level Level, ok bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "trace":
		return TRACE, true
	case "debug":
		return DEBUG, true
	case "info":
		return INFO, true
	case "warn":
		return WARN, true
	case "error":
		return ERROR, true
	case "off":
		return OFF, true
	}
	return INFO, false
}

type Logger struct {
	name string
}

func GetLogger(name string) *Logger {
	return &Logger{name: name}
}

func (l *Logger) IsTraceEnabled() bool {
	return threshold <= TRACE
}

// IsDebugEnabled gates NetworkSender's per-packet debugPacket() call, the way
// slf4j's isDebugEnabled() does in Java.
func (l *Logger) IsDebugEnabled() bool {
	return threshold <= DEBUG
}

func (l *Logger) Trace(message string) {
	if threshold <= TRACE {
		l.write("TRACE", message)
	}
}

func (l *Logger) Debug(message string) {
	if threshold <= DEBUG {
		l.write("DEBUG", message)
	}
}

func (l *Logger) Info(message string) {
	if threshold <= INFO {
		l.write("INFO", message)
	}
}

func (l *Logger) Warn(message string) {
	if threshold <= WARN {
		l.write("WARN", message)
	}
}

func (l *Logger) Error(message string) {
	if threshold <= ERROR {
		l.write("ERROR", message)
	}
}

func (l *Logger) write(level string, message string) {
	// Logging never fails the caller: output is a file the tests redirect, and a
	// write that cannot land is a broken log, not a broken game.
	_, _ = fmt.Fprintln(output, time.Now().Format("2006-01-02T15:04:05.000Z07:00")+
		" "+level+" "+l.name+": "+message)
}

// SetOutput redirects the lines, which is how a test captures what the port
// logged. GetOutput is the current target, so a test can put it back.
func SetOutput(file *os.File) {
	output = file
}

func GetOutput() *os.File {
	return output
}
