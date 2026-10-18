package httpapi

import (
	"strings"
	"testing"
)

func TestValidateUserSearch(t *testing.T) {
	for _, test := range []struct {
		name    string
		input   string
		want    string
		wantNil bool
		wantErr bool
	}{
		// An absent filter lists every account rather than failing.
		{name: "absent", input: "", wantNil: true},
		{name: "blank", input: "   ", wantNil: true},
		{name: "one character", input: "a", wantErr: true},
		{name: "one character after trim", input: "  a  ", wantErr: true},
		{name: "minimum", input: "ab", want: "ab"},
		{name: "trimmed", input: "  user@example.com  ", want: "user@example.com"},
		{name: "maximum", input: strings.Repeat("a", 100), want: strings.Repeat("a", 100)},
		{name: "too long", input: strings.Repeat("a", 101), wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, fields := validateUserSearch(test.input)
			if (fields != nil) != test.wantErr {
				t.Fatalf("fields=%v wantErr=%v", fields, test.wantErr)
			}
			if test.wantErr {
				return
			}
			if test.wantNil {
				if got != nil {
					t.Fatalf("got %q want no filter", *got)
				}
				return
			}
			if got == nil || *got != test.want {
				t.Fatalf("got %v want %q", got, test.want)
			}
		})
	}
}

func TestEmailConfirmed(t *testing.T) {
	const stored = "Person@Example.com"
	for _, test := range []struct {
		name  string
		typed string
		want  bool
	}{
		{name: "exact", typed: "Person@Example.com", want: true},
		{name: "different case", typed: "person@example.com", want: true},
		{name: "surrounding whitespace", typed: "  person@example.com  ", want: true},
		{name: "blank", typed: "   "},
		{name: "different account", typed: "person@example.org"},
		// A prefix must not pass, or a typo could delete the wrong account.
		{name: "prefix", typed: "person@example.co"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := emailConfirmed(test.typed, stored); got != test.want {
				t.Fatalf("got %v want %v", got, test.want)
			}
		})
	}
}
