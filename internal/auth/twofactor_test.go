package auth

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cachearr/internal/db"
	"cachearr/internal/secret"
)

const pw = "correct horse"

type world struct {
	*Service
	t     *testing.T
	u     *User
	clock atomic.Int64
	sec   []byte
	keys  []string
}

func (w *world) code() string { return totp(w.sec, w.clock.Load()/stepSeconds) }
func (w *world) later()       { w.clock.Add(stepSeconds) }
func (w *world) signIn(code, ip string) error {
	_, _, err := w.SignIn(w.t.Context(), "sam", pw, code, ip)
	return err
}
func (w *world) reload() *User {
	u, err := w.get(w.t.Context(), w.db, w.u.ID)
	if err != nil {
		w.t.Fatal(err)
	}
	return u
}

func enrolled(t *testing.T) *world {
	d, err := db.Open(t.Context(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	box, _ := secret.New(make([]byte, 32))
	w := &world{Service: New(d, box), t: t}
	w.clock.Store(time.Now().Unix())
	w.now = func() time.Time { return time.Unix(w.clock.Load(), 0) }
	if w.u, err = w.Setup(t.Context(), "sam", pw); err != nil {
		t.Fatal(err)
	}
	token, _, _ := w.SignIn(t.Context(), "sam", pw, "", "a")
	if _, err := w.StartTwoFactor(t.Context(), w.u, "a", "wrong password"); err == nil {
		t.Fatal("setup needs the password")
	}
	e, err := w.StartTwoFactor(t.Context(), w.u, "a", pw)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(e.QR, "data:image/png;base64,") {
		t.Error("no QR image")
	}
	w.sec, _ = b32.DecodeString(e.Secret)
	if err := w.signIn("", "a"); err != nil {
		t.Fatalf("unfinished setup must not lock anyone out: %v", err)
	}
	if _, err := w.ConfirmTwoFactor(t.Context(), w.u, token, "abcdef"); err == nil {
		t.Fatal("wrong first code accepted")
	}
	if w.keys, err = w.ConfirmTwoFactor(t.Context(), w.u, token, w.code()); err != nil {
		t.Fatal(err)
	}
	if _, err := w.FromToken(t.Context(), token); err != nil {
		t.Error("the device that turned it on should stay signed in")
	}
	var n int
	if d.QueryRow("SELECT COUNT(*) FROM sessions").Scan(&n); n != 1 {
		t.Errorf("%d sessions left, want only this one", n)
	}
	w.u = w.reload()
	w.later()
	return w
}

func TestStandardCodes(t *testing.T) { // examples published in RFC 6238, last 6 digits
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 20000000000: "353130"} {
		if got := totp([]byte("12345678901234567890"), at/30); got != want {
			t.Errorf("%d: %s, want %s", at, got, want)
		}
	}
}

func TestCodesWorkOnce(t *testing.T) {
	w := enrolled(t)
	if err := w.signIn("", "a"); !errors.Is(err, ErrNeedsCode) {
		t.Fatalf("password alone: %v", err)
	}
	c := w.code()
	if err := w.signIn(" "+c[:3]+" "+c[3:], "a"); err != nil {
		t.Fatal(err)
	}
	if err := w.signIn(c, "a"); err == nil {
		t.Error("a code worked twice")
	}
	old := w.code()
	w.clock.Add(3 * stepSeconds)
	if err := w.signIn(old, "a"); err == nil {
		t.Error("an old code worked")
	}
	if err := w.signIn(w.code(), "a"); err != nil {
		t.Error(err)
	}
}

func TestRecoveryKeysWorkOnce(t *testing.T) {
	w := enrolled(t)
	seen := map[string]bool{}
	for _, k := range w.keys {
		seen[k] = true
	}
	if len(seen) != 10 || w.u.KeysLeft != 10 {
		t.Fatalf("%d keys, %d left", len(seen), w.u.KeysLeft)
	}
	var stored string
	w.db.QueryRow("SELECT group_concat(key_hash) FROM recovery_keys").Scan(&stored)
	if strings.Contains(stored, cleanCode(w.keys[0])) {
		t.Error("keys are stored in readable form")
	}
	for i, k := range w.keys {
		if i == 0 {
			k = strings.ToLower(strings.ReplaceAll(k, "-", " "))
		}
		if err := w.signIn(k, "a"); err != nil {
			t.Fatalf("key %d: %v", i, err)
		}
		if err := w.signIn(k, "a"); err == nil {
			t.Fatalf("key %d worked twice", i)
		}
	}
	if n := w.reload().KeysLeft; n != 0 {
		t.Errorf("%d left", n)
	}
	if err := w.signIn(w.code(), "a"); err != nil {
		t.Errorf("the app should still work: %v", err)
	}
}

func TestOneKeyUsedAtTheSameMoment(t *testing.T) {
	w := enrolled(t)
	var ok atomic.Int32
	var wg sync.WaitGroup
	for _, ip := range []string{"a", "b", "c", "d", "e", "f"} {
		wg.Go(func() {
			if w.signIn(w.keys[0], ip) == nil {
				ok.Add(1)
			}
		})
	}
	wg.Wait()
	if ok.Load() != 1 {
		t.Errorf("one key signed in %d times", ok.Load())
	}
}

func TestGuessingCodesIsSlowed(t *testing.T) {
	w := enrolled(t)
	var we *WaitError
	for i := range 11 { // a new address each time, and the password step in between
		ip := string(rune('a' + i))
		w.signIn("", ip)
		if err := w.signIn("000000", ip); errors.As(err, &we) != (i == 10) {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	w = enrolled(t)
	for range 5 {
		w.signIn("", "a") // asking for a code must not reset the count
		w.signIn("000000", "a")
	}
	if err := w.signIn(w.code(), "a"); !errors.As(err, &we) {
		t.Errorf("same address: %v", err)
	}
}

func TestChangingTwoFactor(t *testing.T) {
	w := enrolled(t)
	ctx := t.Context()
	if _, err := w.StartTwoFactor(ctx, w.u, "a", pw); !errors.Is(err, ErrTwoFactorOn) {
		t.Errorf("starting again: %v", err)
	}
	if _, err := w.RenewRecoveryKeys(ctx, w.u, "a", pw, ""); err == nil {
		t.Error("new keys without a code")
	}
	if _, err := w.RenewRecoveryKeys(ctx, w.u, "a", "wrong password", w.keys[1]); err == nil {
		t.Error("new keys without the password")
	}
	fresh, err := w.RenewRecoveryKeys(ctx, w.u, "a", pw, w.keys[1]) // not used up by the failed try
	if err != nil {
		t.Fatal(err)
	}
	if w.signIn(w.keys[2], "a") == nil {
		t.Error("an old key survived renewal")
	}
	if err := w.StopTwoFactor(ctx, w.u, "a", pw, "000000"); err == nil {
		t.Error("turned off with a wrong code")
	}
	if err := w.StopTwoFactor(ctx, w.u, "a", pw, fresh[0]); err != nil {
		t.Fatal(err)
	}
	if u := w.reload(); u.TwoFactor || u.KeysLeft != 0 {
		t.Errorf("%+v", u)
	}
	if err := w.signIn("", "a"); err != nil {
		t.Error(err)
	}
}

func TestResets(t *testing.T) {
	w := enrolled(t)
	w.box, _ = secret.New(append(make([]byte, 31), 1)) // secret.key lost and replaced
	if err := w.signIn(w.code(), "a"); err == nil || !strings.Contains(err.Error(), "recovery key") {
		t.Errorf("%v", err)
	}
	if err := w.signIn(w.keys[0], "a"); err != nil {
		t.Errorf("recovery keys must not depend on secret.key: %v", err)
	}
	if err := w.ResetTwoFactor(t.Context(), "SAM"); err != nil {
		t.Fatal(err)
	}
	if err := w.signIn("", "a"); err != nil {
		t.Error(err)
	}
	if w.ResetTwoFactor(t.Context(), "sam") == nil || w.ResetTwoFactor(t.Context(), "nobody") == nil {
		t.Error("the command should say when there's nothing to do")
	}
}
