// Package i18n holds the text the application prints.
//
// Three sources, all merged into one table because Play merged them the same way: conf/messages (the
// app's own keys), the messages of the crud module (tools/play-1.7.1/modules/crud/conf/messages), and
// those of the secure module. Messages.get(key) answers the key itself when it is unknown, so a typo
// shows up on the page instead of a blank — that behaviour is kept.
//
// The crud values carry "&{%s}", which Play passes to String.format unchanged: the ampersand is not an
// escape marker here, and the captured pages really do render "&{Attachment}". Reproducing that
// literal text is part of the parity, so the table below is copied verbatim, not tidied.
package i18n

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Flash slot names. Play's flash() map is keyed by these and main.html renders each as a Bulma
// message with its own colour class.
const (
	FlashSuccess = "success"
	FlashError   = "error"
	FlashOK      = "ok"
	FlashWarning = "warning"
)

// messages is the merged table. Values are exactly what Play serves.
var messages = map[string]string{
	// conf/messages
	"success.forum.locked":   "The forum has been locked.",
	"success.forum.unlocked": "The forum has been unlocked.",
	"error.forum.locked":     "This forum is not open for posting.",
	"success.topic.hidden":   "The topic has been hidden.",
	"success.topic.restored": "The topic has been restored.",
	"success.topic.locked":   "The topic has been locked.",
	"success.topic.unlocked": "The topic has been unlocked.",
	"success.topic.moved":    "The topic has been moved.",
	"success.topic.deleted":  "The topic has been deleted.",
	"error.topic.locked":     "This topic is not open for replying.",
	"secure.error":           "Oops, unknown email or password.",

	// modules/crud/conf/messages
	"crud.title":                 "Administration",
	"crud.home":                  "Home",
	"crud.blank":                 "New",
	"crud.index.title":           "Choose the object to edit",
	"crud.index.objectType":      "Object type",
	"crud.index.action":          "",
	"crud.index.add":             "Add",
	"crud.add":                   "Add &{%s}",
	"crud.list.title":            "&{%s}",
	"crud.list.size":             "%d &{%s}",
	"crud.list.totalSize":        "%d total",
	"crud.pagination.previous":   "« Previous",
	"crud.pagination.next":       "Next »",
	"crud.pagination.last":       "Last »»",
	"crud.pagination.first":      "«« First",
	"crud.show.title":            "Edit &{%s}",
	"crud.save":                  "Save",
	"crud.saveAndContinue":       "Save and continue editing",
	"crud.cancel":                "Cancel",
	"crud.hasErrors":             "Please correct errors",
	"crud.blank.title":           "Add &{%s}",
	"crud.saveAndAddAnother":     "Save and create another",
	"crud.delete":                "Delete &{%s}",
	"crud.created":               "The &{%s} has been created",
	"crud.saved":                 "The &{%s} has been saved",
	"crud.deleted":               "The &{%s} has been deleted",
	"crud.delete.error":          "Cannot delete this object",
	"crud.search":                "Search",
	"crud.none":                  "(None)",
	"crud.selectValue":           "(Please select a value)",
	"crud.help.required":         "Required.",
	"crud.help.minlength":        "Min length is %d.",
	"crud.help.maxlength":        "Max length is %d.",
	"crud.help.email":            "Valid email address.",
	"crud.help.dateformat":       "&{%s} format.",
	"crud.help.numeric":          "Numeric.",
	"crud.help.min":              "Must be greater than %d.",
	"crud.help.future":           "In the future.",
	"crud.help.past":             "In the past.",
	"crud.help.after":            "After %s.",
	"crud.help.before":           "Before %s.",
	"crud.help.range":            "Between %d and %d",

	// framework/resources/messages, used by JavaExtensions.since(): the "16 years ago" cells of the
	// forum lists, topic pages, and mailboxes.
	"since.seconds": "%s second%s ago",
	"since.minutes": "%s minute%s ago",
	"since.hours":   "%s hour%s ago",
	"since.days":    "%s day%s ago",
	"since.months":  "%s month%s ago",
	"since.years":   "%s year%s ago",
	"since.format":  "MMM d, yyyy",

	// modules/secure/conf/messages
	"secure.title":     "",
	"secure.username":  "Username:",
	"secure.password":  "Password:",
	"secure.remember":  "Remember me",
	"secure.signin":    "Sign in",
	"secure.logout":    "You have been logged out.",
	"secure.not.authenticated":   "Authentication required",
	"secure.auth.forbidden":      "Forbidden",

	// framework/resources/messages, the validation text MessagesPlugin loads first (framework defaults,
	// then module messages, then conf/messages). MessagesPlugin.onActionInvocation reads them through
	// Messages.get, so a rejected field prints "Required", not "validation.required".
	"validation.required":   "Required",
	"validation.minSize":    "Minimum size is %2$d",
	"validation.maxSize":    "Maximum size is %2$d",
	"validation.email":      "Invalid email address",
	"validation.range":      "Not in the range %2$d through %3$d",
	"validation.min":        "Cannot be lower than %2$d",
	"validation.max":        "Cannot be greater than %2$d",
	"validation.match":      "Must match %2$s",
	"validation.isTrue":     "Must be checked",
	"validation.equals":     "Must be equal to &{%2$s}",
	"validation.invalid":    "Incorrect value",
	"validation.future":     "Must be in the future",
	"validation.after":      "Must be after %2$s",
	"validation.past":       "Must be in the past",
	"validation.before":     "Must be before %2$s",
	"validation.object":     "Validation failed",
	"validation.notFound":   "Object not found for id %2$s",
	"validation.url":        "Not a valid URL",
	"validation.phone":      "Not a valid phone",
	"validation.ipv4":       "Not a valid IP address",
	"validation.ipv6":       "Not a valid IP v6 address",
	"validation.unique":     "Must be unique",
}

// recursive is play.i18n.Messages.recursive: "&\\{(.*?)\\}". Messages.formatString formats the
// message and then replaces every &{…} with Messages.get(…), so a message may embed another one.
// The crud values use it ("Add &{%s"): the argument is looked up as a key, and an unknown key answers
// itself, which is why /admin/adminforums prints "Add Forum" rather than "Add &{Forum}".
var recursive = regexp.MustCompile(`&\{(.*?)\}`)

// formatSpec is play.i18n.Messages.formatterPattern. Java's String.format understands positional
// conversions ("%2$d"), Go's does not, and the validation messages all use them: Error.message() puts
// the field name at args[0] and the check's variables after it, so "%2$d" is the first variable.
// Go's formatter therefore rewrites the pattern into plain conversions and reorders the arguments.
var formatSpec = regexp.MustCompile("%((\\d+)\\$)?([-#+ 0,(]+)?(\\d+)?([.]\\d+)?([bBhHsScCdoxXeEfgGaAtT])")

// Get returns the message for a key, or the key itself when there is none (Play's behaviour), with
// &{…} references resolved like Messages.get() does.
func Get(key string) string { return format(raw(key)) }

// T formats a message with arguments, like Messages.get(key, args...).
func T(key string, args ...any) string { return format(raw(key), args...) }

// raw is Messages.getMessage(): the table entry, or the key itself when there is none.
func raw(key string) string {
	if v, ok := messages[key]; ok {
		return v
	}
	return key
}

// format is Messages.formatString(): String.format, then &{…} resolution. The depth cap is ours;
// Play recurses freely and would overflow the stack on a self-referencing message.
func format(value string, args ...any) string {
	return formatDepth(value, args, 0)
}

func formatDepth(value string, args []any, depth int) string {
	if depth > 20 {
		return value
	}
	if len(args) > 0 {
		pattern, ordered := positional(value, args)
		value = fmt.Sprintf(pattern, ordered...)
	}
	return recursive.ReplaceAllStringFunc(value, func(m string) string {
		return formatDepth(raw(m[2 : len(m)-1]), nil, depth+1)
	})
}

// positional rewrites a Play message pattern into Go's format syntax. A conversion without a position
// consumes the next argument, as Play's incrementalPosition does; "%N$" picks args[N-1].
func positional(pattern string, args []any) (string, []any) {
	matches := formatSpec.FindAllStringSubmatchIndex(pattern, -1)
	if len(matches) == 0 {
		// Java's String.format ignores arguments the pattern never consumes, which is what
		// Messages.get("crud.index.add", type) relies on: the message is "Add", so the type is dropped.
		// Go's fmt.Sprintf would print "%!(EXTRA string=Forum)".
		return pattern, nil
	}
	out := strings.Builder{}
	ordered := make([]any, 0, len(matches))
	last := 0
	for _, m := range matches {
		out.WriteString(pattern[last:m[0]])
		// The regex nests the position in ((\d+)\$)?, so the digits are the inner group: submatch
		// indexes 2-3 are "2$" as a whole, 4-5 are the number. Flags, width, precision and the verb
		// follow in groups 3..6.
		position := len(ordered) + 1
		if m[4] >= 0 {
			if n, err := strconv.Atoi(pattern[m[4]:m[5]]); err == nil {
				position = n
			}
		}
		verb := pattern[m[12]:m[13]]
		out.WriteString("%")
		if m[6] >= 0 {
			out.WriteString(pattern[m[6]:m[7]])
		}
		if m[8] >= 0 {
			out.WriteString(pattern[m[8]:m[9]])
		}
		if m[10] >= 0 {
			out.WriteString(pattern[m[10]:m[11]])
		}
		out.WriteString(verb)
		if position-1 < len(args) {
			ordered = append(ordered, coerce(verb, args[position-1]))
		} else {
			// Play raises MissingFormatArgumentException here; nothing in this app relies on that, so a
			// numeric conversion prints 0 and a text one prints nothing.
			switch verb {
			case "d", "o", "x", "X":
				ordered = append(ordered, int64(0))
			default:
				ordered = append(ordered, "")
			}
		}
		last = m[1]
	}
	out.WriteString(pattern[last:])
	return out.String(), ordered
}

// coerce is Messages.coolStuff(): "%d" reads its argument as a Long, "%f" as a Double. Play binds both
// through Binder.directBind, so a variable that arrived as a string ("5") is converted before formatting.
func coerce(verb string, arg any) any {
	switch verb {
	case "d", "o", "x", "X":
		switch value := arg.(type) {
		case int:
			return int64(value)
		case int32:
			return int64(value)
		case int64:
			return value
		case uint64:
			return value
		case string:
			n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
			if err != nil {
				return value
			}
			return n
		default:
			return arg
		}
	case "f", "e", "E", "g", "G", "a", "A":
		switch value := arg.(type) {
		case float32:
			return float64(value)
		case float64:
			return value
		case int:
			return float64(value)
		case int64:
			return float64(value)
		case string:
			f, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err != nil {
				return value
			}
			return f
		default:
			return arg
		}
	case "s":
		// Java's String.format renders any object for %s; Go's %s refuses a number ("%!s(int=5)"),
		// which the "5 seconds ago" cells would print.
		if value, ok := arg.(string); ok {
			return value
		}
		return fmt.Sprint(arg)
	default:
		return arg
	}
}

// Date formats a timestamp the way the forum pages do, as Groovy's Date.format("MM/dd, yyyy hh:mma"):
// "11/28, 2026 09:41PM". time.Format cannot express it: its tokens come from the reference time, so "3"
// is the unpadded 12-hour hour and "04" is the minute, and there is no padded 12-hour token. Groovy's
// SimpleDateFormat pads hh and prints mma as an uppercase AM/PM marker, which is what the built string
// below reproduces.
func Date(t time.Time) string {
	hour := t.Hour() % 12
	if hour == 0 {
		hour = 12
	}
	marker := "AM"
	if t.Hour() >= 12 {
		marker = "PM"
	}
	return fmt.Sprintf("%02d/%02d, %d %02d:%02d%s", int(t.Month()), t.Day(), t.Year(), hour, t.Minute(), marker)
}

// DateShort is the form the admin tables print (yyyy-MM-dd HH:mm), matching MySQL's datetime text.
func DateShort(t time.Time) string { return t.Format("2006-01-02 15:04:05") }

// Group is Long.format("###,###"): thousands separated by commas, no fraction digits.
func Group(v int64) string {
	n := strconv.FormatInt(v, 10)
	if v < 0 {
		return "-" + groupDigits(n[1:])
	}
	return groupDigits(n)
}

func groupDigits(digits string) string {
	if len(digits) <= 3 {
		return digits
	}
	parts := make([]string, 0, 4)
	for len(digits) > 3 {
		parts = append(parts, digits[len(digits)-3:])
		digits = digits[:len(digits)-3]
	}
	if digits != "" {
		parts = append(parts, digits)
	}
	out := ""
	for i := len(parts) - 1; i >= 0; i-- {
		if out != "" {
			out += ","
		}
		out += parts[i]
	}
	return out
}

// Pluralize is Groovy's Number.pluralize(): "s" for anything but 1, "" for 1 and 0.
func Pluralize(v int64) string {
	if v == 1 {
		return ""
	}
	return "s"
}

// Plural is tags/pluralize.html: "1,234 topics".
func Plural(size int64, word string) string {
	return Group(size) + " " + word + Pluralize(size)
}

// Score formats PlayedGameScore / PlayerScore points: Java stores them as Integer, and views print
// the number with no grouping.
func Score(points int64) string { return strconv.FormatInt(points, 10) }

// Percent renders the presence ratio of a score (0.523 -> "52%"). The robot page shows it in the
// mini leaderboard's "presence" column.
func Percent(ratio float64) string {
	return strconv.Itoa(int(ratio*100 + 0.5)) + "%"
}

// TrimFloat formats a double the way Groovy prints it: trailing zeros dropped.
func TrimFloat(v float64) string {
	out := strconv.FormatFloat(v, 'f', 2, 64)
	out = strings.TrimRight(out, "0")
	return strings.TrimSuffix(out, ".")
}

// Since is Groovy's Date.since(), JavaExtensions.since(date): "16 years ago", "6 days ago". A date in
// the future prints nothing, as Play's does. The thresholds are Play's exact ones: the month boundary
// is 30 days and the year boundary 365 days, not calendar months.
func Since(t, now time.Time) string { return since(t, now, false) }

// SinceStopAtMonth is Date.since(true): past 30 days it prints the date instead of a month count.
// Play formats it with the "MMM d, yyyy" pattern of the since.format message.
func SinceStopAtMonth(t, now time.Time) string { return since(t, now, true) }

func since(t, now time.Time, stopAtMonth bool) string {
	if now.Before(t) {
		return ""
	}
	delta := int64(now.Sub(t) / time.Second)
	switch {
	case delta < 60:
		return T("since.seconds", delta, Pluralize(delta))
	case delta < 60*60:
		minutes := delta / 60
		return T("since.minutes", minutes, Pluralize(minutes))
	case delta < 24*60*60:
		hours := delta / (60 * 60)
		return T("since.hours", hours, Pluralize(hours))
	case delta < 30*24*60*60:
		days := delta / (24 * 60 * 60)
		return T("since.days", days, Pluralize(days))
	case stopAtMonth:
		return t.Format("Jan 2, 2006")
	case delta < 365*24*60*60:
		months := delta / (30 * 24 * 60 * 60)
		return T("since.months", months, Pluralize(months))
	}
	years := delta / (365 * 24 * 60 * 60)
	return T("since.years", years, Pluralize(years))
}
