package auth

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestGuessingIsSlowed(t *testing.T) {
	th := newThrottle()
	now := time.Now()
	th.now = func() time.Time { return now }
	l := limit{key: "x", free: 5}
	try := func() time.Duration { // after waiting as long as needed
		if w := th.begin(l); w > 0 {
			now = now.Add(w)
			if again := th.begin(l); again > 0 {
				t.Fatal("still waiting", again)
			}
		}
		return th.m["x"].until.Sub(now)
	}
	for n := 1; n <= 22; n++ {
		want := time.Duration(0)
		switch {
		case n >= 20:
			want = 5 * time.Minute
		case n >= 10:
			want = time.Minute
		case n >= 5:
			want = 30 * time.Second
		}
		if got := try(); got != want {
			t.Errorf("after %d: %v, want %v", n, got, want)
		}
	}
	now = now.Add(passwordWindow + time.Second)
	if got := try(); got != 0 {
		t.Error("old ones no longer count:", got)
	}
}

func TestWhoIsKeptWaiting(t *testing.T) {
	w := enrolled(t)
	ctx := t.Context()
	var we *WaitError
	in := func(user, password, ip, known string) error {
		_, _, err := w.SignIn(ctx, user, password, "", ip, known)
		return err
	}
	for range 20 {
		if err := in("sam", "wrong", "", ""); !errors.Is(err, ErrSignIn) {
			t.Fatal("people at home don't wait:", err)
		}
	}
	mark := w.Remember(w.u.ID)
	for n := range 5 {
		in("Sam", "wrong", fmt.Sprintf("2001:db8:0:%d::1", n), "")
	}
	if err := in("sam", pw, "2001:db8:ffff::1", ""); !errors.As(err, &we) {
		t.Error("the account waits, wherever they come from:", err)
	}
	if err := in("sam", pw, "2001:db8:ffff::1", mark); !errors.Is(err, ErrNeedsCode) {
		t.Error("a browser that was here before doesn't:", err)
	}
	if err := in("sam", pw, "2001:db8:ffff::1", w.Remember("someone else")); !errors.As(err, &we) {
		t.Error("another account's mark is worth nothing:", err)
	}
	for range 5 {
		in("sam", "wrong", "2001:db8:ffff::1", mark)
	}
	if err := in("sam", pw, "2001:db8:ffff::1", mark); !errors.As(err, &we) {
		t.Error("it has a count of its own:", err)
	}
	for n := range 5 { // one network, many addresses and names
		in(fmt.Sprint("nobody", n), "wrong", fmt.Sprintf("2001:db8:aaaa::%d", n+1), "")
	}
	if err := in("other", "wrong", "2001:db8:aaaa::99", ""); !errors.As(err, &we) {
		t.Error("an IPv6 network counts as one:", err)
	}

	// From the server's command line.
	if err := w.Unlock(ctx, "nobody"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	if err := w.Unlock(ctx, "SAM"); err != nil {
		t.Fatal(err)
	}
	if err := in("sam", pw, "2001:db8:aaaa::99", ""); !errors.Is(err, ErrNeedsCode) {
		t.Error("unlocked:", err)
	}
	for n := range 5 {
		in("sam", "wrong", fmt.Sprintf("2001:db8:0:%d::1", n), "")
	}
	if err := in("sam", pw, "2001:db8:1::1", ""); !errors.As(err, &we) {
		t.Error("it works once:", err)
	}
}

func TestLongNamesArentKept(t *testing.T) {
	w := enrolled(t)
	before := len(w.throttle.m)
	w.SignIn(t.Context(), strings.Repeat("x", 100000), "wrong", "", "203.0.113.5", "")
	if len(w.throttle.m) != before {
		t.Error("a long name was kept in memory")
	}
	for n := range mostTries + 50 {
		w.throttle.begin(limit{key: fmt.Sprint(n), free: 5})
	}
	if len(w.throttle.m) > mostTries {
		t.Error(len(w.throttle.m))
	}
}

func TestSetupCode(t *testing.T) {
	w := enrolled(t)
	if err := w.CheckSetup("ABCD-EF23", " abcd ef23", "203.0.113.5"); err != nil {
		t.Error(err)
	}
	if w.CheckSetup("", "", "") == nil {
		t.Error("without a code nobody gets in")
	}
	for range 5 {
		w.CheckSetup("ABCD-EF23", "AAAA-AAAA", "203.0.113.5")
	}
	var we *WaitError
	if err := w.CheckSetup("ABCD-EF23", "ABCD-EF23", "203.0.113.5"); !errors.As(err, &we) {
		t.Error(err)
	}
}
