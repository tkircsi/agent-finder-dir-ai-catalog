package directory

import "testing"

func TestParseContextList(t *testing.T) {
	got := ParseContextList(" local,prod ,, staging ")
	want := []string{"local", "prod", "staging"}

	if len(got) != len(want) {
		t.Fatalf("expected %d contexts, got %d: %#v", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("context %d: expected %q, got %q", i, want[i], got[i])
		}
	}
}
