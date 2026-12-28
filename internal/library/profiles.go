package library

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"cachearr/internal/events"
	"cachearr/internal/integrations"
	"cachearr/internal/release"
)

const maxProfiles = 50

type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// UsedProfile is a profile and what uses it.
type UsedProfile struct {
	release.Profile
	Movies  int  `json:"movies"`
	Shows   int  `json:"shows"`
	Default bool `json:"default"` // new movies get it
}

// Profiles lists the built-in ones first, with any changes made to them, then people's own.
func (s *Service) Profiles(ctx context.Context) ([]UsedProfile, error) {
	list, err := profiles(ctx, s.db)
	if err != nil {
		return nil, err
	}
	set, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]UsedProfile, len(list))
	for n, p := range list {
		out[n] = UsedProfile{Profile: p, Default: p.ID == set.Profile}
	}
	rows, err := s.db.QueryContext(ctx, "SELECT profile,SUM(movie),SUM(1-movie) FROM (SELECT profile,1 AS movie FROM movies UNION ALL SELECT profile,0 FROM shows) GROUP BY profile")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var movies, shows int
		if err := rows.Scan(&id, &movies, &shows); err != nil {
			return nil, err
		}
		if i := find(list, id); i >= 0 {
			out[i].Movies, out[i].Shows = movies, shows
		}
	}
	return out, rows.Err()
}

func profiles(ctx context.Context, q querier) ([]release.Profile, error) {
	list := release.BuiltIn()
	rows, err := q.QueryContext(ctx, "SELECT id,data FROM profiles ORDER BY created_at, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, data string
		var p release.Profile
		if err := rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		if data == "" { // a built-in profile someone deleted
			list = slices.DeleteFunc(list, func(p release.Profile) bool { return p.ID == id })
			continue
		}
		if err := json.Unmarshal([]byte(data), &p); err != nil {
			return nil, err
		}
		p.ID = id
		if p.Target == 0 { // saved before there was one
			p.Target = release.EnoughPoints
		}
		if n := find(list, id); n >= 0 {
			p.BuiltIn, p.Changed = true, true
			list[n] = p
		} else {
			p.BuiltIn, p.Changed = false, false
			list = append(list, p)
		}
	}
	return list, rows.Err()
}

func find(list []release.Profile, id string) int {
	return slices.IndexFunc(list, func(p release.Profile) bool { return p.ID == id })
}

func (s *Service) findProfile(ctx context.Context, id string) (release.Profile, bool, error) {
	list, err := profiles(ctx, s.db)
	if err != nil {
		return release.Profile{}, false, err
	}
	n := find(list, id)
	return list[max(n, 0)], n >= 0, nil
}

var errNoProfile = &Stop{"That quality profile no longer exists."}

// SaveProfile changes a profile, or makes a new one when id is empty.
func (s *Service) SaveProfile(ctx context.Context, actor, id string, p release.Profile) (*release.Profile, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	list, err := profiles(ctx, tx)
	if err != nil {
		return nil, err
	}
	action := "profile.changed"
	if id == "" {
		if len(list) >= maxProfiles {
			return nil, &Stop{fmt.Sprintf("You can have up to %d quality profiles.", maxProfiles)}
		}
		id, action = rand.Text(), "profile.added"
	} else if n := find(list, id); n < 0 {
		return nil, errNoProfile
	} else if list[n].BuiltIn {
		p.Base = id // it can always be put back as it came
	}
	bad := p.Clean()
	if slices.ContainsFunc(list, func(x release.Profile) bool { return x.ID != id && strings.EqualFold(x.Name, p.Name) }) {
		bad["name"] = "Another profile has that name."
	}
	if len(bad) > 0 {
		return nil, integrations.FieldErrors(bad)
	}
	p.ID, p.BuiltIn, p.Changed = id, false, false
	b, _ := json.Marshal(p)
	if _, err := tx.ExecContext(ctx, "INSERT INTO profiles VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data", id, string(b), s.Now().Unix()); err != nil {
		return nil, err
	}
	return &p, s.finishProfile(ctx, tx, actor, action, p)
}

// DeleteProfile removes a profile. Whatever used it moves to another one.
func (s *Service) DeleteProfile(ctx context.Context, actor, id, to string) error {
	set, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	list, err := profiles(ctx, tx)
	if err != nil {
		return err
	}
	n, t := find(list, id), find(list, to)
	if n < 0 {
		return errNoProfile
	}
	if len(list) == 1 {
		return &Stop{"This is the only quality profile, so it has to stay."}
	}
	var used int
	if err := tx.QueryRowContext(ctx, "SELECT (SELECT COUNT(*) FROM movies WHERE profile=?1)+(SELECT COUNT(*) FROM shows WHERE profile=?1)", id).Scan(&used); err != nil {
		return err
	}
	if t == n || t < 0 && (to != "" || used > 0 || set.Profile == id) {
		return integrations.FieldErrors{"to": "Choose the profile to use instead."}
	}
	if t >= 0 {
		if _, err := tx.ExecContext(ctx, "UPDATE movies SET profile=? WHERE profile=?", to, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE shows SET profile=? WHERE profile=?", to, id); err != nil {
			return err
		}
		if set.Profile == id {
			set.Profile = to
			b, _ := json.Marshal(set) // for when nobody has saved the settings yet
			if _, err := tx.ExecContext(ctx, "INSERT INTO settings VALUES('library',?) ON CONFLICT(key) DO UPDATE SET value=json_set(value,'$.profile',?)", string(b), to); err != nil {
				return err
			}
		}
	}
	if list[n].BuiltIn { // an empty entry keeps it away until it's restored
		_, err = tx.ExecContext(ctx, "INSERT INTO profiles VALUES(?,'',?) ON CONFLICT(id) DO UPDATE SET data=''", id, s.Now().Unix())
	} else {
		_, err = tx.ExecContext(ctx, "DELETE FROM profiles WHERE id=?", id)
	}
	if err != nil {
		return err
	}
	gone := list[n]
	gone.ID = to // movies that moved may find something now
	return s.finishProfile(ctx, tx, actor, "profile.removed", gone)
}

// RestoreProfiles puts built-in profiles back as they came, even deleted ones: one, or all of them
// if id is empty. People's own profiles aren't touched.
func (s *Service) RestoreProfiles(ctx context.Context, actor, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	action, p, known := "profile.restored", release.Profile{}, false
	for _, b := range release.BuiltIn() {
		if id != "" && id != b.ID {
			continue
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM profiles WHERE id=?", b.ID); err != nil {
			return err
		}
		known = true
		if id != "" {
			action, p = "profile.reset", b
		}
	}
	if !known {
		return errNoProfile
	}
	list, err := profiles(ctx, tx)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, x := range list {
		name := strings.ToLower(x.Name)
		if seen[name] {
			return &Stop{fmt.Sprintf("You have another profile called %s. Rename it first.", x.Name)}
		}
		seen[name] = true
	}
	return s.finishProfile(ctx, tx, actor, action, p)
}

func (s *Service) finishProfile(ctx context.Context, tx *sql.Tx, actor, action string, p release.Profile) error {
	if err := events.Add(ctx, tx, actor, action, p.Name, ""); err != nil {
		return err
	}
	// Movies still without a file may have one now. The rest keep theirs until they're next searched.
	if _, err := tx.ExecContext(ctx, "UPDATE movies SET next_at=0 WHERE status='wanted' AND (profile=? OR ?='profile.restored')", p.ID, action); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE episodes SET next_at=0 WHERE link='' AND show_id IN (SELECT id FROM shows WHERE profile=? OR ?='profile.restored')", p.ID, action); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.hub.Publish("profiles")
	s.hub.Publish(Topic)
	s.hub.Publish(ShowTopic)
	return nil
}
