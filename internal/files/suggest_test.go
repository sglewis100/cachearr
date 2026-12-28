package files

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSuggest(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"library/movies", "library/shows", "Lib2", "other", ".hidden"} {
		if err := os.MkdirAll(filepath.Join(d, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(d, "library.txt"), nil, 0o644)
	os.Symlink(filepath.Join(d, "other"), filepath.Join(d, "library-link"))
	os.Symlink(filepath.Join(d, "library.txt"), filepath.Join(d, "library-file"))
	for typed, want := range map[string][]string{
		"/":             {"/Lib2", "/library", "/library-link", "/other"},
		"/lib":          {"/Lib2", "/library", "/library-link"},
		"/library":      {"/library", "/library-link", "/library/movies", "/library/shows"},
		"/library/":     {"/library/movies", "/library/shows"},
		"/library/s":    {"/library/shows"},
		"/library/none": {},
		"/none/x":       {},
		"/.h":           {"/.hidden"},
	} {
		for n := range want {
			want[n] = d + want[n]
		}
		if got := Suggest(t.Context(), d+typed); !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", typed, got, want)
		}
	}
	if got := Suggest(t.Context(), "library"); len(got) != 0 {
		t.Error(got)
	}
	if got := Suggest(t.Context(), ""); slices.Contains(got, "/proc") || len(got) == 0 {
		t.Error(got)
	}
}
