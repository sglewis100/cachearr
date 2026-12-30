package files

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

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

func TestStretchesCoverTheFile(t *testing.T) {
	const size, length = 1 << 30, 64 << 10
	for range 20 {
		s := stretches(size, length)
		if s[0] != 0 || s[len(s)-1] != size-length {
			t.Fatal(s)
		}
		for n := 1; n < len(s); n++ {
			if s[n]-s[n-1] > size/9 {
				t.Fatal("a tenth of the file wasn't looked at", s)
			}
		}
	}
	if s := stretches(length, length); slices.Max(s) != 0 {
		t.Error(s)
	}
}

func TestVideoStarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.mpg")
	for name, x := range map[string]struct {
		start []byte
		ok    bool
	}{"program stream": {[]byte{0, 0, 1, 0xba}, true}, "plain video": {[]byte{0, 0, 1, 0xb3}, true}, "text": {[]byte("nope"), false}, "nothing": {nil, false}} {
		b := append(x.start, make([]byte, 300<<10)...)
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
		for _, f := range []func(context.Context, string) error{Prove, ProveWell} {
			if err := f(t.Context(), path); (err == nil) != x.ok {
				t.Error(name, err)
			}
		}
	}
}
