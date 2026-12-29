package library

import (
	"context"
	"errors"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/files"
	"cachearr/internal/release"
)

// Coming is a release that was added, but that a slow mount doesn't show yet.
type Coming struct {
	Release string `json:"release"`
	Service string `json:"service"`
	Since   int64  `json:"since"`
	Until   int64  `json:"until"` // when Cachearr stops waiting for it

	kind, hash string
}

// lookAgain is how soon the mount alone is checked for it. What's due is picked up once a minute, so
// this is a little under two of those.
const lookAgain = 100 * time.Second

var aMovie = release.Ref{Season: -1}

// await records what a movie or episode is waiting for. Asking again doesn't make the wait longer.
func (s *Service) await(ctx context.Context, x execer, t *tools, id string, r release.Ref, c *candidate) error {
	p, ok := t.reach(c.service.Type, c.r.Hash).(adapter.Patient)
	if !ok {
		return nil
	}
	now := s.Now()
	if _, err := x.ExecContext(ctx, "DELETE FROM coming WHERE until<?", now.Add(-24*time.Hour).Unix()); err != nil {
		return err
	}
	_, err := x.ExecContext(ctx, `INSERT INTO coming(title_id,season,number,service,name,hash,release,since,until) VALUES(?,?,?,?,?,?,?,?,?)
		ON CONFLICT DO UPDATE SET service=excluded.service, name=excluded.name, hash=excluded.hash, release=excluded.release, since=excluded.since, until=excluded.until WHERE hash<>excluded.hash OR service<>excluded.service OR until<=excluded.since`,
		id, r.Season, r.Number, c.service.Type, c.service.Name, c.r.Hash, c.r.Title, now.Unix(), now.Add(p.Patience()).Unix())
	return err
}

func forget(ctx context.Context, x execer, id string, r release.Ref) error {
	_, err := x.ExecContext(ctx, "DELETE FROM coming WHERE title_id=? AND season=? AND number=?", id, r.Season, r.Number)
	return err
}

// awaited lists what a movie, or a show's episodes, are still waiting for.
func (s *Service) awaited(ctx context.Context, id string) (map[release.Ref]*Coming, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT season,number,service,name,hash,release,since,until FROM coming WHERE title_id=? AND until>?", id, s.Now().Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[release.Ref]*Coming{}
	for rows.Next() {
		var r release.Ref
		c := &Coming{}
		if err := rows.Scan(&r.Season, &r.Number, &c.kind, &c.Service, &c.hash, &c.Release, &c.Since, &c.Until); err != nil {
			return nil, err
		}
		out[r] = c
	}
	return out, rows.Err()
}

// here reports whether the mount shows it by now. If nothing can tell any more, a search has to.
func (s *Service) here(ctx context.Context, c *Coming) (bool, error) {
	t, err := s.tools(ctx)
	if err != nil {
		return false, err
	}
	mount := t.reach(c.kind, c.hash)
	if mount == nil {
		return true, nil
	}
	hash, err := s.theirs(ctx, c.hash)
	if err != nil {
		return false, err
	}
	dir, err := mount.Find(ctx, hash, c.Release, true)
	var no *adapter.Refused
	if errors.As(err, &no) { // it won't come, so something else is needed
		_, err := s.db.ExecContext(ctx, "INSERT INTO avoid(service,hash,until,reason,title) VALUES(?,?,?,?,?) ON CONFLICT DO UPDATE SET until=CASE WHEN until=0 THEN 0 ELSE excluded.until END, reason=excluded.reason, title=excluded.title",
			c.kind, c.hash, s.Now().Add(24*time.Hour).Unix(), no.Message, c.Release)
		return true, err
	}
	if err != nil || dir == "" {
		return false, err
	}
	list, err := files.Walk(ctx, dir)
	return err == nil && len(list) > 0, nil
}

// stillComing looks only for what a movie is waiting for. A new search wouldn't make it show up any
// sooner, and might add something else. It returns false if a search is needed.
func (s *Service) stillComing(ctx context.Context, m *Movie) (bool, error) {
	all, err := s.awaited(ctx, m.ID)
	if err != nil || all[aMovie] == nil || m.link != "" {
		return false, err
	}
	c := all[aMovie]
	switch ok, err := s.here(ctx, c); {
	case ctx.Err() != nil:
		return true, ctx.Err()
	case ok:
		return false, nil
	case err != nil:
		var stop *Stop
		if errors.As(err, &stop) {
			return true, err
		}
		s.log.Warn("could not look for a release that's on its way", "error", err)
	}
	return true, s.settle(ctx, m, slowNote(c.Service)+checksOften, lookAgain, false)
}

func slowNote(service string) string {
	return service + " is getting the release ready, which takes up to 15 minutes."
}

const checksOften = " Cachearr checks for it every couple of minutes."
