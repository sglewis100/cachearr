package appbackup

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/auth"
	"cachearr/internal/db"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/live"
	"cachearr/internal/secret"
	"cachearr/internal/storage"
)

const password = "correct horse battery"

func TestFile(t *testing.T) {
	src := t.TempDir()
	big := make([]byte, 3*piece+17)
	rand.Read(big) // it won't compress, so it takes several pieces
	os.WriteFile(filepath.Join(src, dbFile), big, 0o600)
	os.WriteFile(filepath.Join(src, kyFile), []byte("key"), 0o600)
	var out bytes.Buffer
	if err := write(&out, Header{At: 5, Version: "1", Lock: newLock(password)}, map[string]string{dbFile: filepath.Join(src, dbFile), kyFile: filepath.Join(src, kyFile)}); err != nil {
		t.Fatal(err)
	}
	whole := out.Bytes()
	if bytes.Contains(whole, big[:32]) || bytes.Contains(whole, []byte(password)) {
		t.Error("not encrypted")
	}
	try := func(b []byte, pw string) error {
		_, err := unpack(bytes.NewReader(b), pw, t.TempDir())
		return err
	}
	dir := t.TempDir()
	h, err := unpack(bytes.NewReader(whole), password, dir)
	if err != nil || h.At != 5 {
		t.Fatal(h, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, dbFile)); !bytes.Equal(b, big) {
		t.Error("the contents changed")
	}
	if err := try(whole, "wrong password"); err != ErrPassword {
		t.Error(err)
	}
	if err := try([]byte("something else entirely, long enough"), password); err != ErrNotOurs {
		t.Error(err)
	}
	head := len(magic) + 4 + int(whole[len(magic)+2])<<8 + int(whole[len(magic)+3])
	sealed := piece + 16
	flip := func(n int) []byte { b := bytes.Clone(whole); b[n] ^= 1; return b }
	swapped := bytes.Clone(whole)
	copy(swapped[head:], whole[head+sealed:head+2*sealed])
	copy(swapped[head+sealed:], whole[head:head+sealed])
	for name, b := range map[string][]byte{"cut short": whole[:len(whole)-1], "without its last piece": whole[:head+2*sealed], "only a header": whole[:head], "changed": flip(head + 100), "changed at the end": flip(len(whole) - 1),
		"swapped": swapped, "with more": append(bytes.Clone(whole), 0)} {
		if err := try(b, password); err != ErrDamaged {
			t.Error(name, err)
		}
	}
	date := bytes.Replace(whole, []byte(`"at":5`), []byte(`"at":6`), 1) // the header is covered as well
	if err := try(date, password); err != ErrDamaged {
		t.Error("changed header", err)
	}
}

type home struct {
	*Service
	t         *testing.T
	d         *sql.DB
	conn      *integrations.Service
	dir, id   string
	clock     time.Time
	restarted chan bool
}

func newHome(t *testing.T) *home {
	data := t.TempDir()
	return open(t, data, t.TempDir())
}

func open(t *testing.T, data, dir string) *home {
	d, err := db.Open(t.Context(), filepath.Join(data, dbFile))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	box, err := secret.LoadOrCreate(filepath.Join(data, kyFile), func() (bool, error) { return true, nil })
	if err != nil {
		t.Fatal(err)
	}
	reg := adapter.NewRegistry()
	storage.Register(reg, data)
	log, hub := slog.New(slog.DiscardHandler), live.New()
	conn := integrations.New(d, box, reg, jobs.New(d, log), hub)
	h := &home{Service: New(d, box, conn, hub, log, data, "9.9"), t: t, d: d, conn: conn, dir: dir, clock: time.Date(2026, 12, 28, 12, 0, 0, 0, time.Local), restarted: make(chan bool, 1)}
	h.Now = func() time.Time { return h.clock }
	h.Restart = func() { h.restarted <- true }
	return h
}

func (h *home) place(path string) string {
	h.t.Helper()
	i, err := h.conn.Save(h.t.Context(), "sam", "", integrations.Input{Type: "backup_folder", Name: filepath.Base(path), Values: adapter.Values{"folder": path}})
	if err != nil {
		h.t.Fatal(err)
	}
	return i.ID
}

func (h *home) files(n int) []File {
	h.t.Helper()
	list, err := h.Files(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	return list[n].Files
}

func (h *home) round() {
	h.t.Helper()
	if err := h.Round(h.t.Context()); err != nil {
		h.t.Fatal(err)
	}
}

func (h *home) count(action string) (n int) {
	h.d.QueryRow("SELECT count(*) FROM events WHERE action=?", action).Scan(&n)
	return
}

func TestSchedule(t *testing.T) {
	h := newHome(t)
	good, bad := h.place(h.dir), filepath.Join(h.dir, "gone")
	in := Input{Settings: Settings{When: "daily", Time: "03:00", Keep: 2}}
	var fe integrations.FieldErrors
	if err := h.Save(t.Context(), "sam", in); !errors.As(err, &fe) || fe["password"] == "" {
		t.Fatal(err)
	}
	in.Password = password
	if err := h.Save(t.Context(), "sam", in); err != nil {
		t.Fatal(err)
	}
	h.round()
	if len(h.files(0)) != 0 {
		t.Error("made one for a time that had passed already")
	}
	for range 4 {
		h.clock = h.clock.AddDate(0, 0, 1)
		h.round()
		h.round() // only once
	}
	list := h.files(0)
	if len(list) != 2 || list[0].At != h.clock.Unix() || !list[0].Mine || h.count("app_backup.made") != 4 {
		t.Fatal(list, h.count("app_backup.made"))
	}
	// Another Cachearr's backups in the same place are left alone.
	other := "cachearr-zzzzzz-20200101T000000Z.cachearr"
	os.WriteFile(filepath.Join(h.dir, other), []byte("x"), 0o600)

	// Where it fails, it's tried again, but only there and not forever. It's told once.
	h.place(bad)
	h.clock = h.clock.AddDate(0, 0, 1)
	h.round()
	for range 6 {
		h.clock = h.clock.Add(61 * time.Minute)
		h.round()
	}
	if h.count("app_backup.failed") != 1 || h.count("app_backup.made") != 5 {
		t.Error(h.count("app_backup.failed"), h.count("app_backup.made"))
	}
	st, err := h.State(t.Context())
	if err != nil || len(st.Places) != 2 {
		t.Fatal(st, err)
	}
	for _, p := range st.Places {
		if (p.ID == good) != (p.Error == "") {
			t.Errorf("%+v", p)
		}
	}
	if _, err := os.Stat(filepath.Join(h.dir, other)); err != nil {
		t.Error("removed another Cachearr's backup")
	}
	// It works again once the folder is back.
	os.Mkdir(bad, 0o700)
	h.clock = h.clock.AddDate(0, 0, 1)
	h.round()
	for n := range 2 {
		if h.files(n)[0].At != h.clock.Unix() {
			t.Error("place", n)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(h.data, "backup.tmp")); len(left) != 0 {
		t.Error(left)
	}
}

func TestSlots(t *testing.T) {
	now := time.Date(2026, 12, 28, 2, 0, 0, 0, time.Local) // a Monday
	x := Settings{When: "weekly", Day: 1, Time: "03:00"}
	if a, b := x.slot(now), x.next(now); a.Day() != 21 || time.Unix(b, 0).Day() != 28 {
		t.Error(a, b)
	}
	if a, b := x.slot(now.Add(time.Hour)), x.next(now.Add(time.Hour)); a.Day() != 28 || time.Unix(b, 0).Day() != 4 {
		t.Error(a, b)
	}
}

func TestRestore(t *testing.T) {
	h := newHome(t)
	users := auth.New(h.d, h.box)
	if _, err := users.Setup(t.Context(), "sam", "sams own password"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := users.SignIn(t.Context(), "sam", "sams own password", "", "::1"); err != nil {
		t.Fatal(err)
	}
	id := h.place(h.dir)
	h.d.Exec("INSERT INTO settings VALUES('note','then')")
	if err := h.Save(t.Context(), "sam", Input{Settings: Settings{When: "off", Time: "03:00", Keep: 3}, Password: password}); err != nil {
		t.Fatal(err)
	}
	if err := h.Make(t.Context(), "sam"); err != nil {
		t.Fatal(err)
	}
	h.making.Lock()
	h.making.Unlock()
	name := h.files(0)[0].Name
	h.d.Exec("UPDATE settings SET value='now' WHERE key='note'")

	stop := func(err error, say string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), say) {
			t.Errorf("%v, not %q", err, say)
		}
	}
	stop(h.Restore(t.Context(), "sam", Pick{id, name, "not the password"}), "not the password")
	stop(h.Restore(t.Context(), "sam", Pick{id, "../secret.key", password}), "not found")
	stop(h.Restore(t.Context(), "sam", Pick{Password: password}), "Choose a backup file")
	if x, _ := Apply(h.data); x != nil {
		t.Fatal("a failed restore was set ready")
	}

	// On a new install, from a file.
	f := io.Reader(nil)
	b, err := os.ReadFile(filepath.Join(h.dir, name))
	if err != nil {
		t.Fatal(err)
	}
	f = bytes.NewReader(b)
	n := newHome(t)
	_, err = n.Upload(t.Context(), strings.NewReader("a holiday photo that is not a backup"))
	stop(err, "isn't a Cachearr backup")
	if x, err := n.Upload(t.Context(), f); err != nil || x.Version != "9.9" || x.At != h.clock.Unix() || x.Lock != nil {
		t.Fatal(x, err)
	}
	check := func(h *home, id, name string) {
		t.Helper()
		if err := h.Restore(t.Context(), "sam", Pick{id, name, password}); err != nil {
			t.Fatal(err)
		}
		select {
		case <-h.restarted:
		case <-time.After(5 * time.Second):
			t.Fatal("not started again")
		}
		h.d.Close()
		x, err := Apply(h.data)
		if err != nil || x == nil || x.By != "sam" {
			t.Fatal(x, err)
		}
		if x, err := Apply(h.data); x != nil || err != nil {
			t.Error("restored twice", x, err)
		}
		after := open(t, h.data, h.dir)
		var note string
		var sessions int
		after.d.QueryRow("SELECT value FROM settings WHERE key='note'").Scan(&note)
		after.d.QueryRow("SELECT count(*) FROM sessions").Scan(&sessions)
		if note != "then" || sessions != 0 {
			t.Error(note, sessions)
		}
		// Its key came along, so what's encrypted can be read and backups go on.
		if err := after.Make(t.Context(), "sam"); err != nil {
			t.Error(err)
		}
		after.making.Lock()
		after.making.Unlock()
		if st, _ := after.State(t.Context()); len(st.Places) != 1 || st.Places[0].Error != "" || st.Places[0].At == 0 {
			t.Errorf("%+v", st)
		}
		if _, err := os.Stat(filepath.Join(h.data, "cachearr.db.before-restore.bak")); err != nil {
			t.Error("what it replaced wasn't kept")
		}
	}
	check(n, "", "")
	check(h, id, name)
}

func TestNewerBackup(t *testing.T) {
	h := newHome(t)
	dir := t.TempDir()
	d, err := db.Open(context.Background(), filepath.Join(dir, dbFile))
	if err != nil {
		t.Fatal(err)
	}
	d.Exec("PRAGMA user_version=9999")
	d.Close()
	os.WriteFile(filepath.Join(dir, kyFile), []byte(strings.Repeat("ab", 32)), 0o600)
	if err := h.approve(t.Context(), &Header{Version: "99"}, dir); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Error(err)
	}
}
