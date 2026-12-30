package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"rsc.io/qr"

	"cachearr/internal/events"
)

const (
	RecoveryKeys = 10
	stepSeconds  = 30
)

var (
	ErrNeedsCode   = errors.New("a code is needed to finish signing in")
	ErrTwoFactorOn = errors.New("two-step sign-in is already on")
	ErrNotStarted  = errors.New("two-step setup has not been started")
	errWrongCode   = Invalid("code", "That code didn't work. Codes change every 30 seconds and work once, so try the next one. If it keeps failing, check your device's clock.")
	b32            = base32.StdEncoding.WithPadding(base32.NoPadding)
)

// totp is the standard authenticator code (RFC 6238: SHA-1, 6 digits, 30 seconds).
func totp(secret []byte, step int64) string {
	h := hmac.New(sha1.New, secret)
	binary.Write(h, binary.BigEndian, step)
	s := h.Sum(nil)
	o := s[len(s)-1] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(s[o:])&0x7fffffff)%1000000)
}

// CodeForTest gives the code an authenticator app would show for a setup key.
func CodeForTest(setupKey string, at time.Time) string {
	secret, _ := b32.DecodeString(setupKey)
	return totp(secret, at.Unix()/stepSeconds)
}

// match returns the step a code belongs to, allowing one step of clock drift either way.
func match(secret []byte, code string, now time.Time) (int64, bool) {
	at, found := int64(0), false
	for d := int64(-1); d <= 1; d++ {
		step := now.Unix()/stepSeconds + d
		if subtle.ConstantTimeCompare([]byte(totp(secret, step)), []byte(code)) == 1 {
			at, found = step, true
		}
	}
	return at, found
}

func totpOwner(id string) string { return "totp:" + id }

func hashKey(id, key string) string {
	h := sha256.Sum256([]byte(id + ":" + key))
	return hex.EncodeToString(h[:])
}

func cleanCode(s string) string {
	return strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "\u00a0", "").Replace(s))
}

func isTOTP(code string) bool { return len(code) == 6 && strings.Trim(code, "0123456789") == "" }

// spend checks a code or recovery key and uses it up. It runs inside the transaction
// that acts on it, so one code can never do two things, and a failed action wastes nothing.
func (s *Service) spend(ctx context.Context, tx *sql.Tx, id, name, input string) error {
	code := cleanCode(input)
	if isTOTP(code) {
		var sealed []byte
		if err := tx.QueryRowContext(ctx, "SELECT totp_secret FROM users WHERE id=?", id).Scan(&sealed); err != nil {
			return err
		}
		secret, err := s.box.Open(sealed, totpOwner(id))
		if err != nil {
			return Invalid("code", "Cachearr can't read your authenticator setup. Use a recovery key instead.")
		}
		step, ok := match(secret, code, s.now())
		if !ok {
			return errWrongCode
		}
		return used(tx.ExecContext(ctx, "UPDATE users SET totp_step=? WHERE id=? AND totp_step<?", step, id, step))
	}
	if err := used(tx.ExecContext(ctx, "UPDATE recovery_keys SET used_at=? WHERE user_id=? AND key_hash=? AND used_at=0", s.now().Unix(), id, hashKey(id, code))); err != nil {
		return err
	}
	return events.Add(ctx, tx, name, "user.recovery_key_used", name, "")
}

func used(r sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n != 1 {
		return errWrongCode
	}
	return nil
}

// prove checks the user's password, and a code when two-step is on, before a sensitive change.
func (s *Service) prove(ctx context.Context, u *User, ip, password, code string, change func(*sql.Tx) error) error {
	ls := []limit{perUser(u.ID, ip), perCode(u.ID)}
	if err := s.begin(ctx, u.Username, u.ID, ls...); err != nil {
		return err
	}
	var hash string
	if err := s.db.QueryRowContext(ctx, "SELECT password_hash FROM users WHERE id=?", u.ID).Scan(&hash); err != nil {
		return err
	}
	if len(password) > 256 || !CheckPassword(hash, password) {
		return Invalid("current", "That isn't your current password.")
	}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		now, err := s.get(ctx, tx, u.ID)
		if err != nil {
			return err
		}
		if now.TwoFactor {
			if err := s.spend(ctx, tx, u.ID, u.Username, code); err != nil {
				return err
			}
		}
		if change == nil {
			return nil
		}
		return change(tx)
	})
	if err == nil {
		s.throttle.succeeded(ls[0].key)
		s.throttle.succeeded(ls[1].key)
	}
	return err
}

type Enrollment struct {
	Secret string `json:"secret"` // for typing in by hand
	QR     string `json:"qr"`     // image as a data address
}

// StartTwoFactor makes a new secret. Nothing changes at sign-in until a code confirms it.
func (s *Service) StartTwoFactor(ctx context.Context, u *User, ip, password string) (*Enrollment, error) {
	if u.TwoFactor {
		return nil, ErrTwoFactorOn
	}
	secret := make([]byte, 20)
	rand.Read(secret)
	text := b32.EncodeToString(secret)
	link := "otpauth://totp/" + url.PathEscape("Cachearr:"+u.Username) + "?" + "secret=" + text + "&issuer=Cachearr"
	img, err := qr.Encode(link, qr.M)
	if err != nil {
		return nil, err
	}
	err = s.prove(ctx, u, ip, password, "", func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE users SET totp_pending=? WHERE id=? AND totp_secret IS NULL", s.box.Seal(secret, totpOwner(u.ID)), u.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &Enrollment{text, "data:image/png;base64," + base64.StdEncoding.EncodeToString(img.PNG())}, nil
}

// ConfirmTwoFactor turns two-step on once the user proves their app works, and returns the
// recovery keys. Only hashes are kept, so this is the one time they can be shown.
func (s *Service) ConfirmTwoFactor(ctx context.Context, u *User, token, code string) ([]string, error) {
	l := perCode(u.ID)
	if err := s.begin(ctx, u.Username, u.ID, l); err != nil {
		return nil, err
	}
	var keys []string
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var pending []byte
		var on bool
		if err := tx.QueryRowContext(ctx, "SELECT totp_pending, totp_secret IS NOT NULL FROM users WHERE id=?", u.ID).Scan(&pending, &on); err != nil {
			return err
		}
		if on {
			return ErrTwoFactorOn
		}
		if len(pending) == 0 {
			return ErrNotStarted
		}
		secret, err := s.box.Open(pending, totpOwner(u.ID))
		if err != nil {
			return err
		}
		step, ok := match(secret, cleanCode(code), s.now())
		if !ok {
			return errWrongCode
		}
		if _, err := tx.ExecContext(ctx, "UPDATE users SET totp_secret=totp_pending,totp_pending=NULL,totp_step=? WHERE id=?", step, u.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=? AND token_hash<>?", u.ID, hashToken(token)); err != nil {
			return err
		}
		if keys, err = newKeys(ctx, tx, u.ID); err != nil {
			return err
		}
		return events.Add(ctx, tx, u.Username, "user.two_factor_on", u.Username, "")
	})
	if err != nil {
		return nil, err
	}
	s.throttle.succeeded(l.key)
	return keys, nil
}

func newKeys(ctx context.Context, tx *sql.Tx, id string) ([]string, error) {
	if _, err := tx.ExecContext(ctx, "DELETE FROM recovery_keys WHERE user_id=?", id); err != nil {
		return nil, err
	}
	out := make([]string, RecoveryKeys)
	for i := range out {
		raw := make([]byte, 10) // 80 random bits: far too many to guess
		rand.Read(raw)
		k := b32.EncodeToString(raw)
		if _, err := tx.ExecContext(ctx, "INSERT INTO recovery_keys(user_id,key_hash) VALUES(?,?)", id, hashKey(id, k)); err != nil {
			return nil, err
		}
		out[i] = k[:4] + "-" + k[4:8] + "-" + k[8:12] + "-" + k[12:]
	}
	return out, nil
}

// RenewRecoveryKeys replaces all recovery keys, used or not.
func (s *Service) RenewRecoveryKeys(ctx context.Context, u *User, ip, password, code string) (keys []string, err error) {
	if !u.TwoFactor {
		return nil, ErrNotStarted
	}
	err = s.prove(ctx, u, ip, password, code, func(tx *sql.Tx) error {
		if keys, err = newKeys(ctx, tx, u.ID); err != nil {
			return err
		}
		return events.Add(ctx, tx, u.Username, "user.recovery_keys_renewed", u.Username, "")
	})
	if err != nil {
		return nil, err
	}
	return keys, nil
}

func (s *Service) StopTwoFactor(ctx context.Context, u *User, ip, password, code string) error {
	return s.prove(ctx, u, ip, password, code, func(tx *sql.Tx) error { return clearTwoFactor(ctx, tx, u.Username, u) })
}

func clearTwoFactor(ctx context.Context, tx *sql.Tx, actor string, u *User) error {
	if _, err := tx.ExecContext(ctx, "UPDATE users SET totp_secret=NULL,totp_pending=NULL,totp_step=0 WHERE id=?", u.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM recovery_keys WHERE user_id=?", u.ID); err != nil {
		return err
	}
	return events.Add(ctx, tx, actor, "user.two_factor_off", u.Username, "")
}

// ResetTwoFactor is for someone with access to the server itself, when an admin is locked out.
func (s *Service) ResetTwoFactor(ctx context.Context, username string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var id string
		err := tx.QueryRowContext(ctx, "SELECT id FROM users WHERE username=?", strings.TrimSpace(username)).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		u, err := s.get(ctx, tx, id)
		if err != nil {
			return err
		}
		if !u.TwoFactor {
			return fmt.Errorf("two-step sign-in isn't on for %s", u.Username)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=?", id); err != nil {
			return err
		}
		return clearTwoFactor(ctx, tx, "Server command", u)
	})
}

// HasSecrets reports whether any user has an encrypted authenticator secret.
func HasSecrets(ctx context.Context, d *sql.DB) (bool, error) {
	var n int
	err := d.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE totp_secret IS NOT NULL").Scan(&n)
	return n > 0, err
}
