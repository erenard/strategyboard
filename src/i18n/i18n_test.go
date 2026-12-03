package i18n

import "testing"

// The three shapes the application uses: a key with no message, a message whose argument is dropped,
// and the validation text whose Java positional conversions Go has to reorder.
func TestMessages(t *testing.T) {
	for _, c := range []struct {
		key  string
		args []any
		want string
	}{
		{key: "unknown.key", want: "unknown.key"},
		{key: "crud.title", want: "Administration"},
		{key: "crud.index.add", args: []any{"Forum"}, want: "Add"},
		{key: "crud.add", args: []any{"Forum"}, want: "Add Forum"},
		{key: "crud.list.size", args: []any{7, "Topics"}, want: "7 Topics"},
		{key: "crud.help.dateformat", args: []any{"yyyy-MM-dd"}, want: "yyyy-MM-dd format."},
		{key: "validation.required", args: []any{"name"}, want: "Required"},
		{key: "validation.minSize", args: []any{"name", 4}, want: "Minimum size is 4"},
		{key: "validation.range", args: []any{"age", 1, 9}, want: "Not in the range 1 through 9"},
		{key: "validation.equals", args: []any{"password", "secret"}, want: "Must be equal to secret"},
		{key: "validation.notFound", args: []any{"id", "42"}, want: "Object not found for id 42"},
		{key: "since.seconds", args: []any{5, "s"}, want: "5 seconds ago"},
		// Java's String.format ignores arguments the pattern never consumes.
		{key: "secure.error", args: []any{"extra"}, want: "Oops, unknown email or password."},
	} {
		if got := T(c.key, c.args...); got != c.want {
			t.Errorf("T(%q, %v) = %q, want %q", c.key, c.args, got, c.want)
		}
	}
}

// An argument a message asks for by position but does not have prints empty rather than panicking: Play
// raises MissingFormatArgumentException, and no page here relies on that.
func TestMissingArgument(t *testing.T) {
	if got := T("validation.minSize", "name"); got != "Minimum size is 0" {
		t.Errorf("T(validation.minSize, name) = %q", got)
	}
}

// coerce is Messages.coolStuff(): Play binds every number through Binder, so "5" arrives as a string
// and %d must still print 5.
func TestCoerce(t *testing.T) {
	if got := T("crud.help.maxlength", "50"); got != "Max length is 50." {
		t.Errorf("T(crud.help.maxlength, \"50\") = %q", got)
	}
	if got := T("crud.help.range", "1", "9"); got != "Between 1 and 9" {
		t.Errorf("T(crud.help.range, 1, 9) = %q", got)
	}
}
