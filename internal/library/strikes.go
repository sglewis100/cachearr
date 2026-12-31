package library

import (
	"cachearr/internal/timing"
	"context"
	"strings"
	"time"

	"cachearr/internal/events"
	"cachearr/internal/release"
)

const (
	everywhere = "*" // the release itself is bad, whichever service has it
	lastStrike = 3
)

// strike counts a confirmed failure against a release: a day off, then three, then half a year.
// Failures while it's already being avoided belong to the same incident.
func (s *Service) strike(ctx context.Context, db execer, service, hash, title, reason string, forever bool, now time.Time) error {
	var known bool // blocked already, so it's no news
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM avoid WHERE service=? AND hash=? AND (until=0 OR strikes>=3))", service, hash).Scan(&known); err != nil {
		return err
	}
	if forever {
		_, err := db.ExecContext(ctx, `INSERT INTO avoid(service,hash,until,reason,title,strikes,struck_at) VALUES(?1,?2,0,?3,?4,1,?5)
			ON CONFLICT DO UPDATE SET wanted='', until=0, reason=excluded.reason, title=excluded.title, strikes=strikes+1, struck_at=excluded.struck_at`, service, hash, reason, title, now.Unix())
		if err == nil && !known {
			err = events.Add(ctx, db, events.System, "release.blocked", title, reason)
		}
		return err
	}
	_, err := db.ExecContext(ctx, `INSERT INTO avoid(service,hash,until,reason,title,strikes,struck_at) VALUES(?1,?2,?6,?3,?4,1,?5)
		ON CONFLICT DO UPDATE SET wanted='', reason=excluded.reason, title=excluded.title, struck_at=excluded.struck_at, strikes=MIN(strikes+1,3),
			until=CASE strikes WHEN 0 THEN ?6 WHEN 1 THEN ?7 ELSE ?8 END
		WHERE until<>0 AND (strikes=0 OR until<=?5)`,
		service, hash, reason, title, now.Unix(), now.Add(s.Timing.For(timing.Strike1)).Unix(), now.Add(s.Timing.For(timing.Strike2)).Unix(), now.Add(s.Timing.For(timing.Strike3)).Unix())
	if err != nil || known {
		return err
	}
	var last bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM avoid WHERE service=? AND hash=? AND strikes>=3)", service, hash).Scan(&last); err != nil || !last {
		return err
	}
	return events.Add(ctx, db, events.System, "release.blocked", title, reason)
}

// forgive takes back the latest strike, when a file turns out to work after all.
func forgive(ctx context.Context, db execer, service, hash string, now time.Time) error {
	_, err := db.ExecContext(ctx, "UPDATE avoid SET strikes=strikes-1, until=? WHERE service IN (?,?) AND hash=? AND strikes>0 AND until<>0", now.Unix(), service, everywhere, hash)
	return err
}

// Avoided is a release that failed, and isn't used for now.
type Avoided struct {
	Service string `json:"service"` // its type, or * for every service
	Hash    string `json:"hash"`
	Title   string `json:"title"`
	Reason  string `json:"reason"`
	Until   int64  `json:"until"` // 0 for good
	Strikes int    `json:"strikes"`
	Wrong   bool   `json:"wrong"` // a person reported it, so it's only kept from that title
	Kind    string `json:"kind"`  // now, wrong or good, as Blacklisted explains
	At      int64  `json:"at"`    // when it last went wrong
	For     string `json:"for"`   // the title it was reported for, as in movies/ABC
}

func (s *Service) Avoided(ctx context.Context) ([]Avoided, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT service,hash,title,reason,until,strikes FROM avoid WHERE title<>'' AND (until=0 OR until>? AND strikes>0) ORDER BY struck_at DESC LIMIT 500", s.Now().Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Avoided{}
	for rows.Next() {
		var a Avoided
		if err := rows.Scan(&a.Service, &a.Hash, &a.Title, &a.Reason, &a.Until, &a.Strikes); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	wrongs, err := s.db.QueryContext(ctx, `SELECT w.hash,w.title,COALESCE(m.title,h.title,''),w.season,w.number,w.actor,h.id IS NOT NULL FROM wrong_releases w
		LEFT JOIN movies m ON m.id=w.title_id LEFT JOIN shows h ON h.id=w.title_id WHERE m.id IS NOT NULL OR h.id IS NOT NULL ORDER BY w.at DESC,w.hash,w.season,w.number LIMIT 500`)
	if err != nil {
		return nil, err
	}
	defer wrongs.Close()
	for wrongs.Next() {
		a := Avoided{Service: everywhere, Wrong: true}
		var name, actor string
		var r release.Ref
		var show bool
		if err := wrongs.Scan(&a.Hash, &a.Title, &name, &r.Season, &r.Number, &actor, &show); err != nil {
			return nil, err
		}
		if show {
			name += ", " + strings.ToLower(release.Label([]release.Ref{r}))
		}
		a.Reason = actor + " reported it as wrong for " + name + "."
		out = append(out, a)
	}
	return out, wrongs.Err()
}

// Allow lets a release be used again. One that a service removed for good stays blocked there.
func (s *Service) Allow(ctx context.Context, actor, service, hash string) error {
	if service == everywhere {
		if done, err := s.allowWrong(ctx, actor, hash); done || err != nil {
			return err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var title string
	var until int64
	if err := tx.QueryRowContext(ctx, "SELECT title,until FROM avoid WHERE service=? AND hash=? AND (until=0 OR strikes>0)", service, hash).Scan(&title, &until); err != nil {
		return ErrNotFound
	}
	if until == 0 {
		return &Stop{"The service removed or refused this release, so Cachearr will never add it there again."}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM avoid WHERE service=? AND hash=?", service, hash); err != nil {
		return err
	}
	if err := events.Add(ctx, tx, actor, "release.allowed", title, ""); err != nil {
		return err
	}
	return tx.Commit()
}

// shares lists the services whose files come through the same mount folder, where a release has only one path.
func (t *tools) shares(service string) []string {
	var out []string
	m := t.mountFor(service)
	for _, d := range append(append([]string{}, types(t.debrids)...), types(t.blind)...) {
		if d != service && m != nil && t.mountFor(d) == m {
			out = append(out, d)
		}
	}
	return out
}
