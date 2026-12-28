package auth

import (
	"context"
	"database/sql"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"

	"cachearr/internal/events"
)

// Details are optional. The name appears in the history beside the username. The address is for
// notifications, and only its owner and those who manage users can see it.
type Details struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

func (d *Details) clean() error {
	d.Name, d.Email = strings.Join(strings.Fields(d.Name), " "), strings.TrimSpace(d.Email)
	if utf8.RuneCountInString(d.Name) > 100 || strings.ContainsFunc(d.Name, func(r rune) bool { return !unicode.IsGraphic(r) }) {
		return Invalid("name", "Use up to 100 ordinary characters.")
	}
	if d.Email == "" {
		return nil
	}
	a, err := mail.ParseAddress(d.Email)
	if err != nil || a.Address != d.Email || len(d.Email) > 254 || !strings.Contains(d.Email[strings.LastIndex(d.Email, "@"):], ".") {
		return Invalid("email", "Enter a full email address, such as sam@example.com.")
	}
	return nil
}

// setDetails saves what changed, and records that it did without repeating the address.
func (s *Service) setDetails(ctx context.Context, tx *sql.Tx, actor string, u *User, d Details) error {
	var what []string
	if d.Name != u.Name {
		what = append(what, "name")
	}
	if d.Email != u.Email {
		what = append(what, "email address")
	}
	if len(what) == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, "UPDATE users SET name=?,email=? WHERE id=?", d.Name, d.Email, u.ID); err != nil {
		return err
	}
	return events.Add(ctx, tx, actor, "user.details_changed", u.Username, strings.Join(what, " and "))
}

// SetDetails changes the user's own name and address.
func (s *Service) SetDetails(ctx context.Context, id string, d Details) (*User, error) {
	if err := d.clean(); err != nil {
		return nil, err
	}
	var out *User
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		u, err := s.get(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := s.setDetails(ctx, tx, u.Username, u, d); err != nil {
			return err
		}
		out, err = s.get(ctx, tx, id)
		return err
	})
	return out, err
}
