package lists

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/auth"
	"cachearr/internal/library"
)

const (
	collectionKeeps = 7 * 24 * time.Hour
	lookKeeps       = 90 * 24 * time.Hour
	// In one go, which is once an hour. MDBList allows 1,000 requests a day with a free key, and the lists and
	// people's trackers need some of them.
	mostTMDB, mostLooks, mostUniverses = 120, 15, 10
)

// starters are the first films of well-known collections, so the page has something to show from the start.
var starters = []int{
	1726, 11, 120, 671, 22, 646, 85, 329, 105, 238, 348, 218, 562, 603, 272, 557, 36657, 954, 9799, 2501, 245891, 1858, 607, 1366, 9659, 744, 152, 438631, 70160, 8966, 411, 259316,
	862, 808, 425, 9502, 10191, 20352, 9806, 12, 920, 585, 150540, 109445, 771, 948, 377, 4232, 176, 9532, 138843, 49018, 158015, 106, 11186, 578, 447332, 620, 941, 161, 1885, 816, 2105, 9336, 207703, 871, 277, 1576, 984, 936,
}

// Collection is one on the overview.
type Collection struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Poster string `json:"poster"`
	Total  int    `json:"total"` // 0 if that isn't known yet
	Have   int    `json:"have"`  // in the library
}

// Opened is one with all its titles.
type Opened struct {
	Collection
	Items   []*Title `json:"items"`
	Trouble string   `json:"trouble,omitempty"`
	Rights
}

type kept struct {
	Collection
	items     []adapter.Listed
	known     bool
	at, tried int64
}

func tidy(name string) string { return strings.TrimSuffix(name, " Collection") }

func (s *Service) collections(ctx context.Context, where string, args ...any) ([]*kept, error) {
	var out []*kept
	err := s.rows(ctx, func(r *sql.Rows) error {
		k := &kept{}
		var items string
		if err := r.Scan(&k.ID, &k.Name, &k.Poster, &items, &k.known, &k.at, &k.tried); err != nil {
			return err
		}
		out = append(out, k)
		err := json.Unmarshal([]byte(items), &k.items)
		k.Total = len(k.items)
		for _, x := range k.items { // one without a cover of its own
			if k.Poster == "" {
				k.Poster = x.Poster
			}
		}
		return err
	}, "SELECT id,name,poster,items,known,at,tried FROM collections "+where, args...)
	return out, err
}

// count notes how much of each is in the library.
func (s *Service) count(ctx context.Context, list []*kept) error {
	here := map[at]bool{}
	if err := s.rows(ctx, func(r *sql.Rows) error {
		var k at
		err := r.Scan(&k.kind, &k.tmdb)
		here[k] = true
		return err
	}, "SELECT 'movie',tmdb_id FROM movies UNION ALL SELECT 'show',tmdb_id FROM shows"); err != nil {
		return err
	}
	for _, k := range list {
		k.Have = 0
		for _, x := range k.items {
			if here[at{x.Kind, x.TMDB}] {
				k.Have++
			}
		}
	}
	return nil
}

// Collections gives those worth showing, or those that match some words, also ones that were never opened.
func (s *Service) Collections(ctx context.Context, words string) ([]Collection, error) {
	list, err := s.collections(ctx, "WHERE name<>''")
	if err != nil {
		return nil, err
	}
	if err := s.count(ctx, list); err != nil {
		return nil, err
	}
	words = strings.ToLower(strings.TrimSpace(words))
	out := []Collection{}
	for _, k := range list {
		if words == "" && (k.known || k.Have > 0) && k.Total != 1 || words != "" && strings.Contains(strings.ToLower(k.Name), words) {
			out = append(out, k.Collection)
		}
	}
	slices.SortFunc(out, func(a, b Collection) int { // those partly here first
		return cmp.Or(cmp.Compare(min(b.Have, 1), min(a.Have, 1)), strings.Compare(sortable(a.Name), sortable(b.Name)))
	})
	if words == "" || len(words) > 100 {
		return out, nil
	}
	meta, err := s.showcase(ctx)
	if err != nil {
		return nil, err
	}
	if meta == nil {
		return out, nil
	}
	more, err := meta.SearchCollections(ctx, words)
	if err != nil {
		return nil, &library.Stop{Message: explain(err)}
	}
	for _, x := range more {
		c := Collection{ID: key("tmdb", x.ID), Name: tidy(x.Name), Poster: x.Poster}
		if !slices.ContainsFunc(out, func(o Collection) bool { return o.ID == c.ID }) {
			out = append(out, c)
		}
	}
	return out, nil
}

func sortable(name string) string { return strings.TrimPrefix(strings.ToLower(name), "the ") }

// Collection gives one with its titles.
func (s *Service) Collection(ctx context.Context, u *auth.User, id string) (*Opened, error) {
	site, n, _ := strings.Cut(id, "-")
	if num(n) <= 0 || key(site, num(n)) != id || site != "tmdb" && site != "mdblist" {
		return nil, library.ErrNotFound
	}
	trouble := ""
	get := func() (*kept, error) {
		list, err := s.collections(ctx, "WHERE id=?", id)
		if err != nil || len(list) == 0 {
			return nil, err
		}
		return list[0], nil
	}
	k, err := get()
	if err != nil {
		return nil, err
	}
	if k == nil && site != "tmdb" { // the others are found by way of their titles
		return nil, library.ErrNotFound
	}
	if k == nil || k.at < s.Now().Add(-4*collectionKeeps).Unix() {
		func() {
			defer s.lock(id)()
			src, err := s.source(ctx)
			if err == nil {
				err = s.collect(ctx, src, site, num(n), k)
			}
			if err != nil {
				trouble = explain(err)
			}
		}()
		if k, err = get(); err != nil {
			return nil, err
		}
		if k == nil && trouble != "" {
			return nil, &library.Stop{Message: trouble}
		}
	}
	if k == nil || k.Name == "" {
		return nil, library.ErrNotFound
	}
	if err := s.count(ctx, []*kept{k}); err != nil {
		return nil, err
	}
	t, err := s.show(ctx, u, k.items, k.at, trouble)
	if err != nil {
		return nil, err
	}
	o := &Opened{Collection: k.Collection, Items: t.Items, Trouble: trouble}
	o.Rights, err = s.rights(ctx, u)
	return o, err
}

func key(site string, n int) string { b, _ := json.Marshal(n); return site + "-" + string(b) }

var errNoSource = errors.New("nothing to read it from")

// collect reads the titles of a collection. One that's gone keeps its place without a name, so it isn't
// asked for all the time.
func (s *Service) collect(ctx context.Context, src adapter.ListSource, site string, n int, old *kept) error {
	id, now := key(site, n), s.Now().Unix()
	name, poster, items := "", "", []adapter.Listed{}
	var err error
	if site == "tmdb" {
		var meta adapter.Showcase
		if meta, err = s.showcase(ctx); err == nil && meta == nil {
			return errNoSource
		}
		var c *adapter.Collected
		if err == nil {
			c, err = meta.Collected(ctx, n)
		}
		if c != nil {
			name, poster, items = tidy(c.Name), c.Poster, append(items, c.Parts...)
		}
	} else {
		if src == nil || old == nil {
			return errNoSource
		}
		name, poster = old.Name, old.Poster
		items, err = src.Items(ctx, n)
	}
	if err != nil {
		if _, e := s.db.ExecContext(ctx, "UPDATE collections SET tried=? WHERE id=?", now, id); e != nil {
			return e
		}
		return err
	}
	b, _ := json.Marshal(items)
	_, err = s.db.ExecContext(ctx, "INSERT INTO collections(id,name,poster,items,at,tried) VALUES(?1,?2,?3,?4,?5,?5) ON CONFLICT(id) DO UPDATE SET name=?2,poster=?3,items=?4,at=?5,tried=?5", id, name, poster, string(b), now)
	return err
}

// gather finds the collections of what's in the library and of the starters, a bit at a time.
func (s *Service) gather(ctx context.Context, src adapter.ListSource) (int, error) {
	meta, err := s.showcase(ctx)
	if err != nil {
		return 0, err
	}
	now, found := s.Now(), 0
	look := func(source, kind string, tmdb int) error {
		_, err := s.db.ExecContext(ctx, "INSERT INTO collection_looks VALUES(?,?,?,?) ON CONFLICT DO UPDATE SET at=excluded.at", source, kind, tmdb, now.Unix())
		return err
	}
	first, _ := json.Marshal(starters)
	note := func(id, name, poster string, known bool) error {
		_, err := s.db.ExecContext(ctx, "INSERT INTO collections(id,name,poster,known) VALUES(?1,?2,?3,?4) ON CONFLICT(id) DO UPDATE SET known=MAX(known,?4)", id, name, poster, known)
		return err
	}
	if meta != nil {
		// What's in the library says which collection it's from.
		if _, err := s.db.ExecContext(ctx, `INSERT INTO collections(id,name,poster) SELECT DISTINCT 'tmdb-'||json_extract(data,'$.collection.id'),'','' FROM movies WHERE json_extract(data,'$.collection.id')>0 ON CONFLICT DO NOTHING`); err != nil {
			return 0, err
		}
		todo, err := s.keys(ctx, "SELECT value FROM json_each(?) WHERE value NOT IN (SELECT tmdb_id FROM collection_looks WHERE source='tmdb' AND kind='movie' AND at>?)", string(first), now.Add(-lookKeeps).Unix())
		if err != nil {
			return 0, err
		}
		for _, n := range todo {
			c, err := meta.Card(ctx, "movie", num(n))
			if err != nil {
				return found, ctx.Err() // the next time, then
			}
			if c != nil && c.Collection > 0 {
				if err := note(key("tmdb", c.Collection), "", "", true); err != nil {
					return found, err
				}
			}
			if err := look("tmdb", "movie", num(n)); err != nil {
				return found, err
			}
		}
	}
	if src != nil {
		type title struct {
			kind string
			tmdb int
			star bool
		}
		var todo []title
		if err := s.rows(ctx, func(r *sql.Rows) error {
			var t title
			err := r.Scan(&t.kind, &t.tmdb, &t.star)
			todo = append(todo, t)
			return err
		}, `SELECT kind,n,MAX(star) FROM (SELECT 'movie' AS kind,value AS n,1 AS star FROM json_each(?1) UNION ALL SELECT 'movie',tmdb_id,0 FROM movies UNION ALL SELECT 'show',tmdb_id,0 FROM shows)
			WHERE NOT EXISTS(SELECT 1 FROM collection_looks l WHERE l.source='mdblist' AND l.kind=kind AND l.tmdb_id=n AND l.at>?2) GROUP BY kind,n ORDER BY ROW_NUMBER() OVER(PARTITION BY MAX(star)),n LIMIT ?3`, string(first), now.Add(-lookKeeps).Unix(), mostLooks); err != nil {
			return found, err
		}
		for _, t := range todo {
			list, err := src.Franchises(ctx, t.kind, t.tmdb)
			if err != nil {
				break // its requests are used up, or it's down
			}
			for _, f := range list {
				if f.Universe { // TMDB has the others
					if err := note(key("mdblist", f.List), f.Name, f.Poster, t.star); err != nil {
						return found, err
					}
				}
			}
			if err := look("mdblist", t.kind, t.tmdb); err != nil {
				return found, err
			}
		}
	}
	due, err := s.collections(ctx, "WHERE at<? AND tried<? ORDER BY at,known DESC LIMIT ?", now.Add(-collectionKeeps).Unix(), now.Add(-turn).Unix(), mostTMDB)
	if err != nil {
		return found, err
	}
	asked, failed := 0, 0
	for _, k := range due {
		site, n, _ := strings.Cut(k.ID, "-")
		if site == "mdblist" {
			if asked++; asked > mostUniverses {
				continue
			}
		}
		err := s.collect(ctx, src, site, num(n), k)
		switch {
		case ctx.Err() != nil:
			return found, ctx.Err()
		case err == nil:
			found++
		case !errors.Is(err, errNoSource):
			if failed++; failed > 3 {
				return found, nil
			}
		}
	}
	return found, nil
}
