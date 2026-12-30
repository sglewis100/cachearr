package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"cachearr/internal/events"
)

// API keys let other apps act for a person. A key never allows more than its owner may do, and one
// that can only read never changes anything. Only a key's hash is stored.

const (
	KeyPrefix = "cachearr_"
	mostKeys  = 20
)

var ErrKey = errors.New("that API key doesn't work")

type Key struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Start     string `json:"start"` // its first characters, to tell keys apart
	Write     bool   `json:"write"` // it may also change things
	CreatedAt int64  `json:"createdAt"`
	UsedAt    int64  `json:"usedAt"` // 0 if never
}

func (s *Service) Keys(ctx context.Context, user string) ([]Key, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name,start,can_write,created_at,used_at FROM api_keys WHERE user_id=? ORDER BY created_at,id", user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Key{}
	for rows.Next() {
		var k Key
		if err := rows.Scan(&k.ID, &k.Name, &k.Start, &k.Write, &k.CreatedAt, &k.UsedAt); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// AddKey makes a key. Its text is returned this once and can't be shown again. A key outlives the
// session it's made in, so it takes the password, like other changes to how someone gets in.
func (s *Service) AddKey(ctx context.Context, u *User, ip, password, code, name string, write bool) (string, *Key, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 60 {
		return "", nil, Invalid("name", "Enter a name of up to 60 characters.")
	}
	text := KeyPrefix + rand.Text()
	k := &Key{ID: rand.Text(), Name: name, Start: text[:len(KeyPrefix)+4], Write: write, CreatedAt: s.now().Unix()}
	err := s.prove(ctx, u, ip, password, code, func(tx *sql.Tx) error {
		var n, same int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(SUM(name=? COLLATE NOCASE),0) FROM api_keys WHERE user_id=?", name, u.ID).Scan(&n, &same); err != nil {
			return err
		}
		if same > 0 {
			return Invalid("name", "You have a key with that name already.")
		}
		if n >= mostKeys {
			return Invalid("name", "You have 20 keys, which is the most. Delete one you no longer use.")
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO api_keys(id,user_id,name,key_hash,start,can_write,created_at) VALUES(?,?,?,?,?,?,?)", k.ID, u.ID, k.Name, hashToken(text), k.Start, k.Write, k.CreatedAt); err != nil {
			return err
		}
		can := "read only"
		if write {
			can = "read and write"
		}
		return events.Add(ctx, tx, u.Username, "user.key_added", u.Username, name+", "+can)
	})
	if err != nil {
		return "", nil, err
	}
	return text, k, nil
}

func (s *Service) RemoveKey(ctx context.Context, u *User, id string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var name string
		if err := tx.QueryRowContext(ctx, "DELETE FROM api_keys WHERE id=? AND user_id=? RETURNING name", id, u.ID).Scan(&name); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		return events.Add(ctx, tx, u.Username, "user.key_removed", u.Username, name)
	})
}

// FromKey finds whose key it is, and whether it may change things. Only wrong keys count as tries, so
// an app that asks often is never slowed down.
func (s *Service) FromKey(ctx context.Context, text, ip string) (*User, bool, error) {
	var id, user string
	var write bool
	var used int64
	err := sql.ErrNoRows
	if strings.HasPrefix(text, KeyPrefix) && len(text) < 100 {
		err = s.db.QueryRowContext(ctx, "SELECT k.id,k.user_id,k.can_write,k.used_at FROM api_keys k JOIN users u ON u.id=k.user_id WHERE k.key_hash=? AND u.disabled=0", hashToken(text)).Scan(&id, &user, &write, &used)
	}
	if errors.Is(err, sql.ErrNoRows) {
		if w := s.throttle.begin(limit{key: "key|" + network(ip), free: 25}); w > 0 {
			return nil, false, &WaitError{w}
		}
		return nil, false, ErrKey
	}
	if err != nil {
		return nil, false, err
	}
	if now := s.now(); now.Sub(time.Unix(used, 0)) > time.Minute {
		if _, err := s.db.ExecContext(ctx, "UPDATE api_keys SET used_at=? WHERE id=?", now.Unix(), id); err != nil {
			return nil, false, err
		}
	}
	u, err := s.get(ctx, s.db, user)
	if errors.Is(err, ErrNotFound) {
		err = ErrKey
	}
	return u, write, err
}
