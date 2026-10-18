package uuidx

import "testing"

func TestRoundTrip(t *testing.T) {
	id, e := New()
	if e != nil {
		t.Fatal(e)
	}
	s := String(id)
	if len(s) != 36 {
		t.Fatalf("unexpected UUID %q", s)
	}
	got, e := Parse(s)
	if e != nil {
		t.Fatal(e)
	}
	if got != id {
		t.Fatalf("round trip changed UUID")
	}
}
func TestParseRejectsInvalid(t *testing.T) {
	if _, e := Parse("not-a-uuid"); e == nil {
		t.Fatal("expected error")
	}
}
