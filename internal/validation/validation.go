// Package validation is play.data.validation: the error list a request carries, and the five checks
// this app uses (@Required, @Email, @MinSize, @Equals, and the programmatic validation.equals()).
//
// Play ran the annotation checks in play.data.validation.ValidationPlugin, which asked OVal to
// validate the action method's parameters before the action body ran. Go has no annotations, so the
// handlers call Apply with the rules in the order the Java signatures declare them, then add their own
// errors, then read HasErrors. The order is what decides the message a field prints, because
// #{error 'name'} shows the first error of that field.
//
// Messages are keys, not text: play.data.validation.Error.message() looks the key up in Messages and
// formats it with the field name at args[0] and the check's variables after it, so "Minimum size is
// %2$d" reads the minSize variable. The table lives in internal/i18n, and its positional conversions
// are handled there.
package validation

import (
	"regexp"
	"strconv"
	"strings"

	"strategyboard/internal/i18n"
)

// Message keys of the checks. They are the framework's keys (tools/play-1.7.1/resources/messages),
// which Play loads as Messages.defaults and conf/messages overrides.
const (
	KeyRequired = "validation.required"
	KeyEmail    = "validation.email"
	KeyMinSize  = "validation.minSize"
	KeyMaxSize  = "validation.maxSize"
	KeyEquals   = "validation.equals"
	KeyInvalid  = "validation.invalid"
)

// Error is play.data.validation.Error. Message is a key; Text() resolves it the way message() does.
type Error struct {
	Field     string
	Message   string
	Variables []string
}

// Text is Error.message(): Messages.get(field) becomes args[0], the check's variables follow, and the
// message key is formatted with them.
func (e Error) Text() string { return e.TextForField(e.Field) }

// TextForField is Error.message(key): the same formatting with an alternate field name.
func (e Error) TextForField(field string) string {
	args := make([]any, len(e.Variables)+1)
	args[0] = i18n.Get(field)
	for i, v := range e.Variables {
		args[i+1] = v
	}
	return i18n.T(e.Message, args...)
}

// Errors is the List<Error> of one request, held by play.data.validation.Validation.current.
type Errors struct {
	list []Error
	keep bool
}

// Restored is ValidationPlugin.restore(): an error list holding the rejections the previous request
// kept, in the order save() wrote them.
func Restored(carried []Error) Errors { return Errors{list: carried} }

// Add is validation.addError(field, message, variables...).
func (v *Errors) Add(field, message string, variables ...string) {
	v.Insert(len(v.list), field, message, variables...)
}

// Insert is validation.insertError: the error is dropped when the field's first error already carries
// the same message key.
func (v *Errors) Insert(index int, field, message string, variables ...string) {
	if first := v.Error(field); first != nil && first.Message == message {
		return
	}
	if index > len(v.list) {
		index = len(v.list)
	}
	v.list = append(v.list[:index], append([]Error{Error{Field: field, Message: message, Variables: variables}}, v.list[index:]...)...)
}

// RemoveField is validation.removeErrors(field).
func (v *Errors) RemoveField(field string) {
	kept := v.list[:0]
	for _, e := range v.list {
		if e.Field != field {
			kept = append(kept, e)
		}
	}
	v.list = kept
}

// RemoveWithMessage is validation.removeErrors(field, message).
func (v *Errors) RemoveWithMessage(field, message string) {
	kept := v.list[:0]
	for _, e := range v.list {
		if e.Field != field || e.Message != message {
			kept = append(kept, e)
		}
	}
	v.list = kept
}

// HasErrors is validation.hasErrors(): true for the rejections carried from the previous request as
// well as this request's, because ValidationPlugin.restore() runs before the annotation checks.
func (v *Errors) HasErrors() bool { return len(v.list) > 0 }

// HasError is validation.hasError(field) / #{ifError 'name'}.
func (v *Errors) HasError(field string) bool { return v.Error(field) != nil }

// Error is validation.error(field): the field's first error, which is the one a template prints.
func (v *Errors) Error(field string) *Error {
	for i := range v.list {
		if v.list[i].Field == field {
			return &v.list[i]
		}
	}
	return nil
}

// ErrorText is #{error 'name'}: the first error's resolved message, or "" when the field is clean.
func (v *Errors) ErrorText(field string) string {
	if e := v.Error(field); e != nil {
		return e.Text()
	}
	return ""
}

// All is validation.errors(): every error, in insertion order.
func (v *Errors) All() []Error { return v.list }

// Keep is validation.keep(): the errors travel to the next request (Play writes them to PLAY_ERRORS).
func (v *Errors) Keep() { v.keep = true }

// Kept is Validation.keep's flag, which ValidationPlugin.save() reads.
func (v *Errors) Kept() bool { return v.keep }

// Result is play.data.validation.ValidationResult: whether a check passed, and the error it raised.
// Message() and Key() are the .message("...") / .key("...") chains that override the check's default
// message and field name.
type Result struct {
	v    *Errors
	err  *Error
	ok   bool
}

// Message is ValidationResult.message(): replaces the error's message key. It does nothing when the
// check passed, exactly as Play's `if (error != null)` does.
func (r Result) Message(message string) Result {
	if r.err != nil {
		r.err.Message = message
	}
	return r
}

// Key is ValidationResult.key(): replaces the field name.
func (r Result) Key(key string) Result {
	if r.err != nil {
		r.err.Field = key
	}
	return r
}

// OK is ValidationResult.ok.
func (r Result) OK() bool { return r.ok }

// ~~~~~~~~~~~~ checks
//
// Each mirrors the OVal check's isSatisfied() and the Error applyCheck() builds: the message key is
// the check's mes field, and the variables are the check's message variables.

// Required is RequiredCheck: null or blank fails. Play's Params give "" for an absent parameter and
// for an empty form field, and both fail here, so the two cases collapse.
func Required(v *Errors, field, value string) Result {
	if strings.TrimSpace(value) == "" {
		return v.fail(field, KeyRequired, nil)
	}
	return Result{v: v, ok: true}
}

// emailPattern is EmailCheck.emailPattern. Java's \w is ASCII, and Go's is too, so the class matches
// the same set of characters.
var emailPattern = regexp.MustCompile(`^[\w!#$%&'*+/=?^_` + "`" + `{|}~-]+(?:\.[\w!#$%&'*+/=?^_` + "`" + `{|}~-]+)*@(?:[\w](?:[\w-]*[\w])?\.)+[a-zA-Z0-9](?:[\w-]*[\w])?$`)

// Email is EmailCheck: an empty value passes, a bad one fails. The signup form's email field is
// @Required @Email, so the empty case is caught by Required, not here.
func Email(v *Errors, field, value string) Result {
	if value == "" {
		return Result{v: v, ok: true}
	}
	if !emailPattern.MatchString(value) {
		return v.fail(field, KeyEmail, nil)
	}
	return Result{v: v, ok: true}
}

// MinSize is MinSizeCheck: empty passes, a shorter value fails. The length counts characters, as
// Java's String.length() does; Play counted UTF-16 units, so a value outside the BMP is one shorter
// here than in Play (see the migration plan's deviation list).
func MinSize(v *Errors, field, value string, min int) Result {
	if value == "" {
		return Result{v: v, ok: true}
	}
	if len([]rune(value)) < min {
		return v.fail(field, KeyMinSize, []string{itoa(min)})
	}
	return Result{v: v, ok: true}
}

// MaxSize is MaxSizeCheck: empty passes, a longer value fails.
func MaxSize(v *Errors, field, value string, max int) Result {
	if value == "" {
		return Result{v: v, ok: true}
	}
	if len([]rune(value)) > max {
		return v.fail(field, KeyMaxSize, []string{itoa(max)})
	}
	return Result{v: v, ok: true}
}

// Equals is validation.equals(key, o, otherName, to): the value must equal the other value, and the
// error's variable is the other parameter's name, which "Must be equal to &{%2$s}" prints.
//
// Play's EqualsCheck resolves the other parameter by name from the same request. Go passes the other
// value in: the annotation rules read it from the posted form (Rule), and this form takes whatever the
// handler looked up, which is how the captcha check compares Cache.get(uuid).
func Equals(v *Errors, field, value, otherName string, otherValue string) Result {
	if value != otherValue {
		return v.fail(field, KeyEquals, []string{otherName})
	}
	return Result{v: v, ok: true}
}

// fail is Validation.applyCheck(): append the error and report it as the result's error.
func (v *Errors) fail(field, message string, variables []string) Result {
	e := Error{Field: field, Message: message, Variables: variables}
	v.list = append(v.list, e)
	return Result{v: v, err: &v.list[len(v.list)-1]}
}

// Kind is one of the five checks an annotated parameter declares.
type Kind int

const (
	KindRequired Kind = iota
	KindEmail
	KindMinSize
	KindMaxSize
	KindEquals
)

// Rule is one annotation on one action parameter. Other is the parameter name @Equals names; Limit is
// @MinSize's or @MaxSize's value.
type Rule struct {
	Field string
	Kind  Kind
	Limit int
	Other string
}

// Apply runs the rules in declaration order, like OVal's validateMethodParameters(). The values come
// from the request's parameters: Play binds each annotated parameter from Scope.Params, which holds the
// POST body merged with the query string.
func Apply(v *Errors, values map[string]string, rules []Rule) {
	for _, rule := range rules {
		value := values[rule.Field]
		switch rule.Kind {
		case KindRequired:
			Required(v, rule.Field, value)
		case KindEmail:
			Email(v, rule.Field, value)
		case KindMinSize:
			MinSize(v, rule.Field, value, rule.Limit)
		case KindMaxSize:
			MaxSize(v, rule.Field, value, rule.Limit)
		case KindEquals:
			Equals(v, rule.Field, value, rule.Other, values[rule.Other])
		}
	}
}

func itoa(v int) string { return strconv.Itoa(v) }
