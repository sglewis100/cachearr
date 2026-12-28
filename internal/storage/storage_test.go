package storage

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cachearr/internal/adapter"
)

// The example from Amazon's own documentation of Signature Version 4.
func TestSignature(t *testing.T) {
	s := &s3{region: "us-east-1", key: "AKIAIOSFODNN7EXAMPLE", secret: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", now: func() time.Time { return time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC) }}
	r, _ := http.NewRequest("GET", "https://examplebucket.s3.amazonaws.com/?"+query(map[string]string{"prefix": "J", "max-keys": "2"}), nil)
	s.sign(r, nothing)
	if a := r.Header.Get("Authorization"); !strings.HasSuffix(a, "Signature=34b48302e7b5fa45bde8084f4b7868a86f0a534bc59db6670ed5711ef69dc6f7") {
		t.Error(a)
	}
}

func TestFolder(t *testing.T) {
	data := t.TempDir()
	reg := adapter.NewRegistry()
	Register(reg, data)
	def, _ := reg.Get("backup_folder")
	open := func(path string) adapter.Store {
		x, err := def.New(adapter.Values{"folder": path})
		if err != nil {
			t.Fatal(err)
		}
		return x.(adapter.Store)
	}
	if h := open(filepath.Join(data, "x")).Check(t.Context()); h.State != adapter.Failed {
		t.Error(h)
	}
	if h := open(data).Check(t.Context()); h.State != adapter.Warning {
		t.Error(h)
	}
	f := open(t.TempDir())
	if h := f.Check(t.Context()); h.State != adapter.OK {
		t.Error(h)
	}
	src := filepath.Join(data, "src")
	os.WriteFile(src, []byte("hello"), 0o600)
	if err := f.Put(t.Context(), "a", src); err != nil {
		t.Fatal(err)
	}
	if list, err := f.Files(t.Context()); err != nil || len(list) != 1 || list[0].Name != "a" || list[0].Size != 5 {
		t.Error(list, err)
	}
	for _, bad := range []string{"../a", "", "/etc/passwd", ".."} {
		if f.Put(t.Context(), bad, src) == nil || f.Delete(t.Context(), bad) == nil {
			t.Error("accepted", bad)
		}
		if r, err := f.Get(t.Context(), bad); err == nil {
			r.Close()
			t.Error("read", bad)
		}
	}
	if err := f.Delete(t.Context(), "a"); err != nil {
		t.Error(err)
	}
}
