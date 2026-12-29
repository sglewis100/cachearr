package library

import (
	"context"
	"slices"

	"cachearr/internal/adapter"
	"cachearr/internal/release"
)

// importPriority is below everything a person asks for and the regular rounds.
const importPriority = -5

// FindShow looks up a show by its number on TheTVDB. It returns 0 if there's no telling which it is.
func (s *Service) FindShow(ctx context.Context, tvdb int) (int, error) {
	meta, err := s.metadata(ctx)
	if err != nil {
		return 0, err
	}
	n, err := meta.FindShow(ctx, tvdb)
	return n, explain(err)
}

// Numbers returns the titles in the library by their TMDB numbers, and shows by their TVDB numbers too.
func (s *Service) Numbers(ctx context.Context, shows bool) (tmdb, tvdb map[int]string, err error) {
	q := "SELECT id,tmdb_id,0 FROM movies"
	if shows {
		q = "SELECT id,tmdb_id,COALESCE(json_extract(data,'$.tvdbId'),0) FROM shows"
	}
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	tmdb, tvdb = map[int]string{}, map[int]string{}
	for rows.Next() {
		var id string
		var a, b int
		if err := rows.Scan(&id, &a, &b); err != nil {
			return nil, nil, err
		}
		tmdb[a] = id
		if b > 0 {
			tvdb[b] = id
		}
	}
	return tmdb, tvdb, rows.Err()
}

// Settled reports whether the first search for a new title is over, and how many files that brought.
func (s *Service) Settled(ctx context.Context, id string) (over bool, files int, err error) {
	var searching bool
	err = s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM jobs WHERE status IN ('queued','running') AND type IN (?2,?3) AND json_extract(payload,'$.ID')=?1),
		(SELECT COUNT(*) FROM movies WHERE id=?1 AND link<>'')+(SELECT COUNT(*) FROM episodes WHERE show_id=?1 AND link<>'')`, id, jobSearch, jobShowSearch).Scan(&searching, &files)
	return !searching, files, err
}

// alike is how close two scores have to be for what's in the account already to decide. Of those,
// only a few are looked up.
const (
	alike  = 3
	lookUp = 5
)

// there notes which of the best releases a mount has already. Using one of those adds nothing to
// the debrid account.
func (s *Service) there(ctx context.Context, t *tools, list []*candidate) {
	top := slices.Clone(list)
	top = slices.DeleteFunc(top, func(c *candidate) bool { return c.r.Hash == "" || release.IsNZB(c.r.Hash) || c.r.Usenet })
	slices.SortStableFunc(top, func(a, b *candidate) int { return b.rank() - a.rank() })
	for n, c := range top {
		if n >= lookUp || c.rank() < top[0].rank()-alike || len(top) == 1 {
			return
		}
		if c.looked {
			continue
		}
		var m adapter.Mounter
		if c.service != nil {
			m = t.reach(c.service.Type, c.r.Hash)
		} else if len(c.untried) > 0 {
			m = t.reach(c.untried[0].Type, c.r.Hash)
		}
		if m == nil {
			continue
		}
		dir, err := m.Find(ctx, c.r.Hash, c.r.Title, false)
		if err != nil {
			return // it only settles ties
		}
		c.looked, c.have = true, dir != ""
	}
}

// order is rank, with ties going to what's there already.
func (c *candidate) order() int {
	if c.last {
		return c.rank() - 1000
	}
	if c.have {
		return c.rank() + alike
	}
	return c.rank()
}

func (s *Service) HasProfile(ctx context.Context, id string) (bool, error) {
	_, ok, err := s.findProfile(ctx, id)
	return ok, err
}
