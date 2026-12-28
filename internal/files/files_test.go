package files

import "testing"

// A mount may serve what was read before from its own cache, so every check has to read somewhere new.
func TestSpotsDiffer(t *testing.T) {
	const size, length = 1 << 30, 64 << 10
	seen := map[int64]bool{}
	for range 50 {
		s := spots(size, length)
		if len(s) != 4 || s[0] != 0 || s[3] != size-length || min(s[1], s[2]) < 0 || max(s[1], s[2]) > size-length {
			t.Fatal(s)
		}
		seen[s[1]], seen[s[2]] = true, true
	}
	if len(seen) < 90 {
		t.Error("only", len(seen), "different places")
	}
	if s := spots(length, length); s[1] != 0 {
		t.Error(s)
	}
}
