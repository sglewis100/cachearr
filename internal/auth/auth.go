// Package auth handles users, roles, permissions and sign-in.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"cachearr/internal/events"
	"cachearr/internal/secret"
)

type Permission string

const (
	ViewLibrary        Permission = "library.view"
	CreateRequests     Permission = "requests.create"
	AutoApprove        Permission = "requests.auto_approve"
	ApproveRequests    Permission = "requests.approve"
	ManageLibrary      Permission = "library.manage"
	ManageBlacklist    Permission = "blacklist.manage"
	ManageIntegrations Permission = "integrations.manage"
	ManageSystem       Permission = "system.manage"
	ManageUsers        Permission = "users.manage"
)

const sessionLife = 30 * 24 * time.Hour

var (
	ErrSignIn    = errors.New("that username and password don't match")
	ErrSetupDone = errors.New("setup has already been completed")
	ErrNotFound  = errors.New("user not found")
	ErrLastAdmin = errors.New("at least one active user must be able to manage users")
	ErrNoSession = errors.New("not signed in")
)

// FieldError is a problem with one input, worded for the person filling in the form.
type FieldError struct{ Field, Message string }

func (e *FieldError) Error() string       { return e.Message }
func Invalid(field, message string) error { return &FieldError{field, message} }

type WaitError struct{ Wait time.Duration }

func (e *WaitError) Error() string {
	s := int(e.Wait.Seconds()) + 1
	if s < 90 {
		return fmt.Sprintf("Too many tries. Wait %d seconds.", s)
	}
	return fmt.Sprintf("Too many tries. Wait %d minutes.", (s+59)/60)
}

type User struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	Role      string `json:"role"`
	Disabled  bool   `json:"disabled"`
	Mode      string `json:"mode"`
	Skin      string `json:"skin"`
	CreatedAt int64  `json:"createdAt"`
	TwoFactor bool   `json:"twoFactor"`
	KeysLeft  int    `json:"recoveryKeysLeft"`
	// How many titles they may request in a week: -1 for the usual number, 0 for any number.
	RequestLimit int          `json:"requestLimit"`
	AutoApprove  bool         `json:"autoApprove"` // their requests need no approval
	Permissions  []Permission `json:"permissions,omitempty"`
}

func (u *User) Can(p Permission) bool {
	for _, x := range u.Permissions {
		if x == p {
			return true
		}
	}
	return false
}

type Role struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Permissions []Permission `json:"permissions"`
}

type Service struct {
	db       *sql.DB
	box      *secret.Box
	now      func() time.Time
	throttle *throttle
	dummy    string
}

func New(db *sql.DB, box *secret.Box) *Service {
	return &Service{db: db, box: box, now: time.Now, throttle: newThrottle(), dummy: HashPassword("no such user")}
}

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Service) inTx(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) SetupRequired(ctx context.Context) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&n)
	return n == 0, err
}

var nameRE = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._@-]{1,49}$`)

func validName(n string) (string, error) {
	n = strings.TrimSpace(n)
	if !nameRE.MatchString(n) {
		return "", Invalid("username", "Use 2 to 50 letters, numbers, spaces, dots, dashes, underscores or @.")
	}
	return n, nil
}

func insert(ctx context.Context, tx *sql.Tx, name, hash, role string) (string, error) {
	var ok int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM roles WHERE id=?", role).Scan(&ok); err != nil {
		return "", err
	}
	if ok == 0 {
		return "", Invalid("role", "Choose a role.")
	}
	var taken int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE username=?", name).Scan(&taken); err != nil {
		return "", err
	}
	if taken > 0 {
		return "", Invalid("username", "That username is taken.")
	}
	id := rand.Text()
	_, err := tx.ExecContext(ctx, "INSERT INTO users(id,username,password_hash,role_id,created_at) VALUES(?,?,?,?,?)", id, name, hash, role, time.Now().Unix())
	return id, err
}

// Setup creates the first admin. It works only while there are no users.
func (s *Service) Setup(ctx context.Context, username, password string) (*User, error) {
	if need, err := s.SetupRequired(ctx); err != nil || !need {
		if err == nil {
			err = ErrSetupDone
		}
		return nil, err
	}
	return s.create(ctx, "", username, password, "admin", Details{}, true)
}

func (s *Service) Create(ctx context.Context, actor, username, password, role string, d Details) (*User, error) {
	return s.create(ctx, actor, username, password, role, d, false)
}

func (s *Service) create(ctx context.Context, actor, username, password, role string, d Details, first bool) (*User, error) {
	name, err := validName(username)
	if err != nil {
		return nil, err
	}
	if err := d.clean(); err != nil {
		return nil, err
	}
	if err := validPassword(password); err != nil {
		return nil, err
	}
	hash := HashPassword(password)
	var id string
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if first {
			var n int
			if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				return ErrSetupDone
			}
			actor = name
		}
		if id, err = insert(ctx, tx, name, hash, role); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE users SET name=?,email=? WHERE id=?", d.Name, d.Email, id); err != nil {
			return err
		}
		return events.Add(ctx, tx, actor, "user.created", name, role)
	})
	if err != nil {
		return nil, err
	}
	return s.get(ctx, s.db, id)
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// SignIn returns a session token. Only its hash is stored. ErrNeedsCode means the password
// was right and the same call must be made again with an authenticator code or recovery key.
//
// The address is empty for someone on the local network, and known is the mark of a browser that was here before.
func (s *Service) SignIn(ctx context.Context, username, password, code, ip, known string) (string, *User, error) {
	username = strings.TrimSpace(username)
	if len([]rune(username)) > 64 || len(password) > 256 { // nobody has one, so don't keep it in mind
		return "", nil, ErrSignIn
	}
	var id, name, hash string
	var disabled, twoFactor bool
	err := s.db.QueryRowContext(ctx, "SELECT id,username,password_hash,disabled,totp_secret IS NOT NULL FROM users WHERE username=?", username).Scan(&id, &name, &hash, &disabled, &twoFactor)
	missing := errors.Is(err, sql.ErrNoRows)
	if err != nil && !missing {
		return "", nil, err
	}
	ls := s.tries(username, id, ip, known)
	if err := s.begin(ctx, username, id, ls...); err != nil {
		return "", nil, err
	}
	if missing {
		hash = s.dummy // take the same time, so usernames can't be discovered
	}
	if ok := CheckPassword(hash, password); !ok || missing || disabled {
		return "", nil, ErrSignIn
	}
	// Wrong codes are also counted per account, so guessing from many addresses is slowed too.
	// Only someone with the right password gets this far, so strangers can't lock anyone out.
	guess := perCode(id)
	if twoFactor {
		if strings.TrimSpace(code) == "" {
			s.throttle.refund(ls[0].key, ls[1].key)
			return "", nil, ErrNeedsCode
		}
		if err := s.begin(ctx, username, id, guess); err != nil {
			return "", nil, err
		}
	}
	token := rand.Text() + rand.Text()
	now := time.Now()
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		// Checked again here: the account may have changed while the password was being checked.
		r, err := tx.ExecContext(ctx, "INSERT INTO sessions SELECT ?,id,?,? FROM users WHERE id=? AND disabled=0 AND password_hash=? AND (totp_secret IS NOT NULL)=?",
			hashToken(token), now.Unix(), now.Add(sessionLife).Unix(), id, hash, twoFactor)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return ErrSignIn
		}
		if twoFactor {
			if err := s.spend(ctx, tx, id, name, code); err != nil {
				return err
			}
		}
		return events.Add(ctx, tx, name, "user.signed_in", "", "")
	})
	if err != nil {
		return "", nil, err
	}
	s.throttle.succeeded(ls[0].key, ls[1].key)
	if twoFactor {
		s.throttle.succeeded(guess.key)
	}
	u, err := s.get(ctx, s.db, id)
	return token, u, err
}

func (s *Service) SignOut(ctx context.Context, token string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var name string
	err = tx.QueryRowContext(ctx, "DELETE FROM sessions WHERE token_hash=? RETURNING (SELECT username FROM users WHERE id=user_id)", hashToken(token)).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // already signed out
	}
	if err != nil {
		return err
	}
	if err := events.Add(ctx, tx, name, "user.signed_out", "", ""); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) FromToken(ctx context.Context, token string) (*User, error) {
	if token == "" {
		return nil, ErrNoSession
	}
	now := time.Now()
	h := hashToken(token)
	var id string
	var exp int64
	err := s.db.QueryRowContext(ctx, "SELECT s.user_id,s.expires_at FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.token_hash=? AND s.expires_at>? AND u.disabled=0", h, now.Unix()).Scan(&id, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, err
	}
	if exp < now.Add(sessionLife-24*time.Hour).Unix() { // extend at most once a day
		if _, err := s.db.ExecContext(ctx, "UPDATE sessions SET expires_at=? WHERE token_hash=?", now.Add(sessionLife).Unix(), h); err != nil {
			return nil, err
		}
	}
	u, err := s.get(ctx, s.db, id)
	if errors.Is(err, ErrNotFound) {
		err = ErrNoSession
	}
	return u, err
}

const userColumns = "id,username,name,email,role_id,disabled,mode,skin,created_at,totp_secret IS NOT NULL,(SELECT COUNT(*) FROM recovery_keys k WHERE k.user_id=users.id AND k.used_at=0),request_limit,auto_approve"

func permissions(ctx context.Context, q queryer, role string) ([]Permission, error) {
	rows, err := q.QueryContext(ctx, "SELECT permission FROM role_permissions WHERE role_id=? ORDER BY permission", role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Permission{}
	for rows.Next() {
		var p Permission
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Service) get(ctx context.Context, q queryer, id string) (*User, error) {
	u := &User{}
	err := q.QueryRowContext(ctx, "SELECT "+userColumns+" FROM users WHERE id=?", id).
		Scan(&u.ID, &u.Username, &u.Name, &u.Email, &u.Role, &u.Disabled, &u.Mode, &u.Skin, &u.CreatedAt, &u.TwoFactor, &u.KeysLeft, &u.RequestLimit, &u.AutoApprove)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.Permissions, err = permissions(ctx, q, u.Role)
	return u, err
}

// User is one person, with what they may do.
func (s *Service) User(ctx context.Context, id string) (*User, error) { return s.get(ctx, s.db, id) }

func (s *Service) List(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+userColumns+" FROM users ORDER BY username")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Username, &u.Name, &u.Email, &u.Role, &u.Disabled, &u.Mode, &u.Skin, &u.CreatedAt, &u.TwoFactor, &u.KeysLeft, &u.RequestLimit, &u.AutoApprove); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Service) Roles(ctx context.Context) ([]Role, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT r.id,r.name,p.permission FROM roles r JOIN role_permissions p ON p.role_id=r.id ORDER BY r.rank,p.permission")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Role{}
	for rows.Next() {
		var id, name string
		var p Permission
		if err := rows.Scan(&id, &name, &p); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].ID != id {
			out = append(out, Role{ID: id, Name: name})
		}
		out[len(out)-1].Permissions = append(out[len(out)-1].Permissions, p)
	}
	return out, rows.Err()
}

type Change struct {
	Role     *string `json:"role"`
	Disabled *bool   `json:"disabled"`
	Password *string `json:"password"`
	Name     *string `json:"name"`
	Email    *string `json:"email"`
	// ResetTwoFactor turns two-step sign-in off for someone who lost their device and keys.
	ResetTwoFactor bool  `json:"resetTwoFactor"`
	RequestLimit   *int  `json:"requestLimit"`
	AutoApprove    *bool `json:"autoApprove"`
}

// Update changes another user's account. Disabling or a new password ends their sessions.
func (s *Service) Update(ctx context.Context, actor, id string, c Change) (*User, error) {
	hash := ""
	if c.Password != nil {
		if err := validPassword(*c.Password); err != nil {
			return nil, err
		}
		hash = HashPassword(*c.Password)
	}
	var out *User
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		u, err := s.get(ctx, tx, id)
		if err != nil {
			return err
		}
		log := func(action, detail string) error { return events.Add(ctx, tx, actor, action, u.Username, detail) }
		d := Details{u.Name, u.Email}
		if c.Name != nil {
			d.Name = *c.Name
		}
		if c.Email != nil {
			d.Email = *c.Email
		}
		if err := d.clean(); err != nil {
			return err
		}
		if err := s.setDetails(ctx, tx, actor, u, d); err != nil {
			return err
		}
		if c.Role != nil && *c.Role != u.Role {
			var ok int
			if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM roles WHERE id=?", *c.Role).Scan(&ok); err != nil {
				return err
			}
			if ok == 0 {
				return Invalid("role", "Choose a role.")
			}
			if _, err := tx.ExecContext(ctx, "UPDATE users SET role_id=? WHERE id=?", *c.Role, id); err != nil {
				return err
			}
			if err := log("user.role_changed", u.Role+" to "+*c.Role); err != nil {
				return err
			}
		}
		limit, auto := u.RequestLimit, u.AutoApprove
		if c.RequestLimit != nil {
			limit = *c.RequestLimit
		}
		if c.AutoApprove != nil {
			auto = *c.AutoApprove
		}
		if limit < -1 || limit > 1000 {
			return Invalid("requestLimit", "Enter a number from 1 to 1000.")
		}
		if limit != u.RequestLimit || auto != u.AutoApprove {
			if _, err := tx.ExecContext(ctx, "UPDATE users SET request_limit=?,auto_approve=? WHERE id=?", limit, auto, id); err != nil {
				return err
			}
			if err := log("user.requests_changed", ""); err != nil {
				return err
			}
		}
		if c.Disabled != nil && *c.Disabled != u.Disabled {
			if _, err := tx.ExecContext(ctx, "UPDATE users SET disabled=? WHERE id=?", *c.Disabled, id); err != nil {
				return err
			}
			action := "user.enabled"
			if *c.Disabled {
				action = "user.disabled"
			}
			if err := log(action, ""); err != nil {
				return err
			}
		}
		if hash != "" {
			if _, err := tx.ExecContext(ctx, "UPDATE users SET password_hash=? WHERE id=?", hash, id); err != nil {
				return err
			}
			if err := log("user.password_reset", ""); err != nil {
				return err
			}
			// Someone else may have made a key while they were in the account.
			if _, err := tx.ExecContext(ctx, "DELETE FROM api_keys WHERE user_id=?", id); err != nil {
				return err
			}
		}
		if c.ResetTwoFactor && u.TwoFactor {
			if err := clearTwoFactor(ctx, tx, actor, u); err != nil {
				return err
			}
		}
		if hash != "" || c.ResetTwoFactor || (c.Disabled != nil && *c.Disabled) {
			if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=?", id); err != nil {
				return err
			}
		}
		if err := keepsAdmin(ctx, tx); err != nil {
			return err
		}
		out, err = s.get(ctx, tx, id)
		return err
	})
	return out, err
}

func keepsAdmin(ctx context.Context, tx *sql.Tx) error {
	var n int
	err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM users u JOIN role_permissions p ON p.role_id=u.role_id WHERE u.disabled=0 AND p.permission=?", string(ManageUsers)).Scan(&n)
	if err == nil && n == 0 {
		err = ErrLastAdmin
	}
	return err
}

func (s *Service) Delete(ctx context.Context, actor, id string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		u, err := s.get(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := events.Add(ctx, tx, actor, "user.deleted", u.Username, ""); err != nil { // while the name is still known
			return err
		}
		// What they asked for and someone decided stays in the history, under their name.
		if _, err := tx.ExecContext(ctx, "DELETE FROM requests WHERE user_id=? AND status='pending'", id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE requests SET username=?,name=? WHERE user_id=?", u.Username, u.Name, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM users WHERE id=?", id); err != nil {
			return err
		}
		return keepsAdmin(ctx, tx)
	})
}

// ChangePassword changes the user's own password and ends their other sessions.
func (s *Service) ChangePassword(ctx context.Context, u *User, token, ip, current, next string) error {
	if err := validPassword(next); err != nil {
		return err
	}
	l := perUser(u.ID, ip)
	if err := s.begin(ctx, u.Username, u.ID, l); err != nil {
		return err
	}
	var hash string
	if err := s.db.QueryRowContext(ctx, "SELECT password_hash FROM users WHERE id=?", u.ID).Scan(&hash); err != nil {
		return err
	}
	if len(current) > 256 || !CheckPassword(hash, current) {
		return Invalid("current", "That isn't your current password.")
	}
	s.throttle.succeeded(l.key)
	newHash := HashPassword(next)
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE users SET password_hash=? WHERE id=?", newHash, u.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=? AND token_hash<>?", u.ID, hashToken(token)); err != nil {
			return err
		}
		return events.Add(ctx, tx, u.Username, "user.password_changed", u.Username, "")
	})
}

func (s *Service) SetAppearance(ctx context.Context, id, mode, skin string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE users SET mode=?,skin=? WHERE id=?", mode, skin, id)
	return err
}

func (s *Service) PruneSessions(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at<=?", time.Now().Unix())
	return err
}
