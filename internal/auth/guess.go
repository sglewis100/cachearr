package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"

	"cachearr/internal/events"
)

// Everywhere an address is asked for here, an empty one means a person on the local network. Their wrong
// passwords aren't counted. Wrong two-step codes always are.

const unlockFor = 15 * time.Minute

// tries are the limits for a wrong password. A browser that signed in to the account before has a count of
// its own, so strangers who know a username can't keep its owner waiting.
func (s *Service) tries(username, id, ip, known string) []limit {
	if ip == "" {
		return []limit{{}, {}}
	}
	if n := s.knows(id, known); n != "" {
		return []limit{{key: "known|" + id + "|" + n, free: 5}, {}}
	}
	return []limit{{key: "u|" + strings.ToLower(username), free: 5}, {key: "ip|" + network(ip), free: 5}}
}

func perUser(id, ip string) limit {
	if ip == "" {
		return limit{}
	}
	return limit{key: "pw|" + id, free: 5}
}

func perCode(id string) limit { return limit{key: "code|" + id, free: 10, code: true} }

func knownOwner(id string) string { return "known|" + id }

// Remember makes the mark of a browser that signed in to an account.
func (s *Service) Remember(id string) string {
	return base64.RawURLEncoding.EncodeToString(s.box.Seal([]byte(rand.Text()), knownOwner(id)))
}

func (s *Service) knows(id, mark string) string {
	b, err := base64.RawURLEncoding.DecodeString(mark)
	if id == "" || mark == "" || err != nil {
		return ""
	}
	n, err := s.box.Open(b, knownOwner(id))
	if err != nil {
		return ""
	}
	return string(n)
}

// begin counts a try at an account, unless someone at the server just unlocked it.
func (s *Service) begin(ctx context.Context, username, id string, ls ...limit) error {
	w := s.throttle.begin(ls...)
	if w > 0 && id != "" && s.unlocked(ctx, id) {
		name := "u|" + strings.ToLower(username)
		s.throttle.forget(func(k string) bool {
			return k == name || k == "pw|"+id || k == "code|"+id || strings.HasPrefix(k, "known|"+id+"|") || strings.HasPrefix(k, "ip|")
		})
		w = s.throttle.begin(ls...)
	}
	if w > 0 {
		return &WaitError{w}
	}
	return nil
}

// unlocked is true once for each time the account was unlocked.
func (s *Service) unlocked(ctx context.Context, id string) bool {
	var v string
	if s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=?", "unlock."+id).Scan(&v) != nil {
		return false // the usual case, without a write
	}
	if s.db.QueryRowContext(ctx, "DELETE FROM settings WHERE key=? RETURNING value", "unlock."+id).Scan(&v) != nil {
		return false
	}
	at, _ := strconv.ParseInt(v, 10, 64)
	return s.now().Sub(time.Unix(at, 0)) < unlockFor
}

// Unlock ends the wait after too many wrong passwords or codes. It's for the command line, so the running
// Cachearr finds a note in the database.
func (s *Service) Unlock(ctx context.Context, username string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var id, name string
		err := tx.QueryRowContext(ctx, "SELECT id,username FROM users WHERE username=?", strings.TrimSpace(username)).Scan(&id, &name)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO settings VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", "unlock."+id, strconv.FormatInt(s.now().Unix(), 10)); err != nil {
			return err
		}
		return events.Add(ctx, tx, "Server command", "user.unlocked", name, "")
	})
}

// Prove checks that whoever is signed in knows the password, and has a code if two-step sign-in is on.
func (s *Service) Prove(ctx context.Context, u *User, ip, password, code string) error {
	return s.prove(ctx, u, ip, password, code, nil)
}

// CheckSetup compares the code that a new Cachearr shows in its log.
func (s *Service) CheckSetup(want, got, ip string) error {
	plain := strings.NewReplacer("-", "", " ", "")
	want, got = plain.Replace(want), strings.ToUpper(plain.Replace(got))
	l := limit{}
	if ip != "" {
		l = limit{key: "setup|" + network(ip), free: 5}
	}
	if w := s.throttle.begin(l); w > 0 {
		return &WaitError{w}
	}
	if want == "" || subtle.ConstantTimeCompare([]byte(want), []byte(got)) != 1 {
		return Invalid("setupCode", "That isn't the setup code.")
	}
	s.throttle.succeeded(l.key)
	return nil
}
