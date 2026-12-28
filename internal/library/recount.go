package library

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"cachearr/internal/adapter"
	"cachearr/internal/release"
)

const availability = "Availability"

// gain is the points for having the same release on n of the connected debrid services. It's worth
// more on several: if one fails, the very same file carries on from another, subtitles included.
func (s *Service) gain(n int) int {
	total := max(int(s.services.Load()), 1)
	return cachedGain * min(n, total) / total
}

func (s *Service) cachedOn(n int) release.Point {
	total := max(int(s.services.Load()), 1)
	return release.Point{Label: availability, Value: fmt.Sprintf("Cached on %d of %d", min(n, total), total), Got: s.gain(n), Max: cachedGain}
}

// held is what a linked file gets for its availability now.
func (s *Service) held(c *Copy) int {
	for _, p := range c.Points {
		if p.Label == availability {
			return max(p.Got, 0)
		}
	}
	return s.gain(1)
}

// countServices notes how many debrid services a mount can show files of.
func (s *Service) countServices(ctx context.Context) error {
	t, _, err := s.mounts(ctx)
	if err != nil {
		return err
	}
	all, err := s.conn.Ready(ctx, adapter.Debrid)
	if err != nil {
		return err
	}
	n := 0
	for _, d := range all {
		if t.mountFor(d.Type) != nil || t.usenetFor(&d) != nil {
			n++
		}
	}
	s.services.Store(int32(n))
	return nil
}

// recount corrects the availability of linked files and backups, which changes as backups of the
// same release come and go. Without an id it covers the whole library.
func (s *Service) recount(ctx context.Context, id string) error {
	if err := s.countServices(ctx); err != nil {
		return err
	}
	where := func(column string) string {
		if id == "" {
			return ""
		}
		return " AND " + column + "=?1"
	}
	args := []any{}
	if id != "" {
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT 'copies',rowid,movie_id,0,0,service_id,hash,points,health FROM copies WHERE current=1`+where("movie_id")+`
		UNION ALL SELECT 'episode_copies',rowid,show_id,season,number,service_id,hash,points,health FROM episode_copies WHERE current=1`+where("show_id")+`
		UNION ALL SELECT 'backups',rowid,title_id,season,number,service_id,hash,points,health FROM backups WHERE 1`+where("title_id"), args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	type file struct {
		table, id, service, hash, points, health string
		row                                      int64
		ref                                      release.Ref
	}
	type key struct {
		id, hash string
		ref      release.Ref
	}
	var all []file
	on := map[key]map[string]bool{}
	for rows.Next() {
		var f file
		if err := rows.Scan(&f.table, &f.row, &f.id, &f.ref.Season, &f.ref.Number, &f.service, &f.hash, &f.points, &f.health); err != nil {
			return err
		}
		all = append(all, f)
		if f.hash != "" && (f.health == "" || f.health == "suspect") {
			k := key{f.id, f.hash, f.ref}
			if on[k] == nil {
				on[k] = map[string]bool{}
			}
			on[k][f.service] = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	movies, shows := false, false
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, f := range all {
		var v release.Verdict
		if json.Unmarshal([]byte(f.points), &v.Points) != nil || len(v.Points) == 0 {
			continue
		}
		p := s.cachedOn(max(len(on[key{f.id, f.hash, f.ref}]), 1))
		n := slices.IndexFunc(v.Points, func(p release.Point) bool { return p.Label == availability })
		if n >= 0 && v.Points[n] == p {
			continue
		}
		if n < 0 {
			v.Points = append(v.Points, p)
		} else {
			v.Points[n] = p
		}
		points, err := json.Marshal(v.Points)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE "+f.table+" SET points=?,score=? WHERE rowid=? AND points=?", string(points), v.Score(), f.row, f.points); err != nil {
			return err
		}
		movies, shows = movies || f.table != "episode_copies", shows || f.table != "copies"
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if movies {
		s.hub.Publish(Topic)
	}
	if shows {
		s.hub.Publish(ShowTopic)
	}
	return nil
}

// recounted is for after a change that has been made already, so a failure only waits for the next round.
func (s *Service) recounted(ctx context.Context, id string) {
	if err := s.recount(context.WithoutCancel(ctx), id); err != nil {
		s.log.Error("could not count where releases are cached", "error", err)
	}
}
