package secret

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestSecrets(t *testing.T) {
	p := filepath.Join(t.TempDir(), "secret.key")
	yes, no := func() (bool, error) { return true, nil }, func() (bool, error) { return false, nil }
	if _, err := LoadOrCreate(p, no); err == nil {
		t.Fatal("a missing key must be reported when secrets exist")
	}
	b, err := LoadOrCreate(p, yes)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
		t.Errorf("key file mode %v", st.Mode())
	}
	x, y := b.Seal([]byte("hello-key"), "one"), b.Seal([]byte("hello-key"), "one")
	if bytes.Equal(x, y) || bytes.Contains(x, []byte("hello")) {
		t.Error("sealed values must be unique and unreadable")
	}
	again, err := LoadOrCreate(p, no)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := again.Open(x, "one"); err != nil || string(v) != "hello-key" {
		t.Errorf("%q %v", v, err)
	}
	if _, err := again.Open(x, "two"); err == nil {
		t.Error("a value moved to another record must not open")
	}
	x[len(x)-1] ^= 1
	if _, err := again.Open(x, "one"); err == nil {
		t.Error("a changed value must not open")
	}
	other, _ := New(make([]byte, 32))
	if _, err := other.Open(y, "one"); err == nil {
		t.Error("another key must not open it")
	}
	os.WriteFile(p, []byte("junk"), 0o600)
	if _, err := LoadOrCreate(p, yes); err == nil {
		t.Error("a damaged key must not be replaced")
	}
}
