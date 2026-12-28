package files

import "testing"

// A mount may serve what was read before from its own cache, so every check has to read somewhere new.
func TestSpotsDiffer(t *testing.T) {
	const size, length = 1 << 30, 64 << 10
	seen := map[int64]bool{}
	for range 50 {
		s := spots(size, length)
		if len(s) != 3 || s[0] != 0 || s[2] != size-length || s[1] < 0 || s[1] > size-length {
			t.Fatal(s)
		}
		seen[s[1]] = true
	}
	if len(seen) < 45 {
		t.Error("only", len(seen), "different places")
	}
	if s := spots(length, length); s[1] != 0 {
		t.Error(s)
	}
}
