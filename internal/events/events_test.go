package events

import "testing"

func TestPlace(t *testing.T) {
	for part, want := range map[string]string{"": "", " 1x2 ": "1x2", " 1x2 1x3 ": "1x0", " 1x0 ": "1x0", " 1x2 2x1 ": "", " 0x5 ": "0x5", " none ": ""} {
		if got := Place(part); got != want {
			t.Errorf("%q leads to %q, not %q", part, got, want)
		}
	}
}
