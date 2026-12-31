package lists

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"sync"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/auth"
)

// cardKeeps is how long a title's name and poster are used before they're read again. TMDB allows six months.
const cardKeeps = 90 * 24 * time.Hour

// Title is one on a list, with how it stands here. What its button does follows from that.
type Title struct {
	adapter.Listed
	ID       string `json:"id,omitempty"`    // set if it's in the library
	State    string `json:"state,omitempty"` // ready, some, missing, unreleased or unwanted, or unreleased for one that isn't here
	Request  *Asked `json:"request,omitempty"`
	Declined bool   `json:"declined,omitempty"` // this person's last request for it was
	Who      string `json:"who,omitempty"`      // the person an award was for
	Won      bool   `json:"won,omitempty"`
}

// Asked is a request that waits for an answer.
type Asked struct {
	ID   string `json:"id"`
	Mine bool   `json:"mine"`
	Get  string `json:"get,omitempty"`
}

type at struct {
	kind string
	tmdb int
}

type card struct {
	adapter.Listed
	released string
}

func numbers(list []*Title, kind string) string {
	n := []int{}
	for _, t := range list {
		if t.Kind == kind {
			n = append(n, t.TMDB)
		}
	}
	b, _ := json.Marshal(n)
	return string(b)
}

// dress gives titles without a picture theirs from TMDB. Whatever can't be had in time comes the next time.
func (s *Service) dress(ctx context.Context, list []*Title) error {
	have := map[at]card{}
	old := s.Now().Add(-cardKeeps).Unix()
	for _, kind := range []string{"movie", "show"} {
		if err := s.rows(ctx, func(r *sql.Rows) error {
			c := card{Listed: adapter.Listed{Kind: kind}}
			var genres string
			if err := r.Scan(&c.TMDB, &c.Title, &c.Year, &c.Poster, &genres, &c.released); err != nil {
				return err
			}
			have[at{kind, c.TMDB}] = c
			return json.Unmarshal([]byte(genres), &c.Genres)
		}, "SELECT tmdb_id,title,year,poster,genres,released FROM cards WHERE kind=? AND at>? AND tmdb_id IN (SELECT value FROM json_each(?))", kind, old, numbers(list, kind)); err != nil {
			return err
		}
	}
	missing := map[at]bool{}
	for _, t := range list {
		k := at{t.Kind, t.TMDB}
		if _, ok := have[k]; !ok && t.TMDB > 0 && t.Poster == "" {
			missing[k] = true
		}
	}
	if len(missing) > 0 {
		meta, err := s.showcase(ctx)
		if err != nil {
			return err
		}
		if meta != nil {
			short, stop := context.WithTimeout(ctx, patient)
			defer stop()
			var mu sync.Mutex
			var wg sync.WaitGroup
			slots := make(chan struct{}, 10)
			for k := range missing {
				wg.Go(func() {
					select {
					case slots <- struct{}{}:
					case <-short.Done():
						return
					}
					defer func() { <-slots }()
					c, err := meta.Card(short, k.kind, k.tmdb)
					if err != nil {
						return
					}
					if c == nil {
						c = &adapter.Card{Listed: adapter.Listed{Kind: k.kind, TMDB: k.tmdb}}
					}
					if s.keep(ctx, c) == nil {
						mu.Lock()
						have[k] = card{c.Listed, c.Released}
						mu.Unlock()
					}
				})
			}
			wg.Wait()
		}
	}
	today := s.Now().Format(time.DateOnly)
	for _, t := range list {
		if c, ok := have[at{t.Kind, t.TMDB}]; ok && c.Title != "" {
			if t.Title == "" || t.Poster == "" {
				t.Title = c.Title
			}
			if t.Poster == "" {
				t.Poster = c.Poster
			}
			if t.Year == 0 {
				t.Year = c.Year
			}
			if len(t.Genres) == 0 {
				t.Genres = c.Genres
			}
			if c.released == "" || c.released > today {
				t.State = "unreleased"
			}
		} else if t.Year > s.Now().Year() {
			t.State = "unreleased"
		}
	}
	return nil
}

func (s *Service) keep(ctx context.Context, c *adapter.Card) error {
	if c.Genres == nil {
		c.Genres = []string{}
	}
	g, _ := json.Marshal(c.Genres)
	_, err := s.db.ExecContext(ctx, "INSERT INTO cards VALUES(?,?,?,?,?,?,?,?) ON CONFLICT DO UPDATE SET title=excluded.title,year=excluded.year,poster=excluded.poster,genres=excluded.genres,released=excluded.released,at=excluded.at",
		c.Kind, c.TMDB, c.Title, c.Year, c.Poster, string(g), c.Released, s.Now().Unix())
	return err
}

// mark says which titles are in the library, how they're getting on, and what someone asked for.
func (s *Service) mark(ctx context.Context, u *auth.User, list []*Title) error {
	type here struct{ id, state string }
	lib, open, no := map[at]here{}, map[at]*Asked{}, map[at]bool{}
	now := s.Now().Unix()
	for kind, q := range map[string]string{
		"movie": `SELECT tmdb_id,id,CASE WHEN link<>'' THEN 'ready' WHEN wanted=0 THEN 'unwanted' WHEN status='waiting' THEN 'unreleased' ELSE 'missing' END FROM movies WHERE tmdb_id IN (SELECT value FROM json_each(?2)) AND ?1>0`,
		"show": `SELECT h.tmdb_id,h.id,COALESCE((SELECT CASE WHEN SUM(link='' AND wanted=1 AND aside=0 AND air_at<>0 AND air_at<=?1)>0 THEN CASE WHEN SUM(link<>'')>0 THEN 'some' ELSE 'missing' END
			WHEN SUM(link<>'')>0 THEN 'ready' WHEN SUM(link='' AND wanted=1 AND aside=0)>0 THEN 'unreleased' END FROM episodes WHERE show_id=h.id),'unwanted') FROM shows h WHERE h.tmdb_id IN (SELECT value FROM json_each(?2))`,
	} {
		if err := s.rows(ctx, func(r *sql.Rows) error {
			k, h := at{kind: kind}, here{}
			err := r.Scan(&k.tmdb, &h.id, &h.state)
			lib[k] = h
			return err
		}, q, now, numbers(list, kind)); err != nil {
			return err
		}
	}
	// Others' requests are only for those who may approve them. The newest come last, so they count.
	if err := s.rows(ctx, func(r *sql.Rows) error {
		var k at
		a := &Asked{}
		var status string
		if err := r.Scan(&k.kind, &k.tmdb, &a.ID, &a.Get, &status, &a.Mine); err != nil {
			return err
		}
		if status == "pending" {
			if x := open[k]; x == nil || !x.Mine { // their own first
				open[k] = a
			}
		}
		if a.Mine {
			no[k] = status == "declined"
		}
		return nil
	}, "SELECT kind,tmdb_id,id,get,status,user_id=?1 FROM requests WHERE status<>'approved' AND (user_id=?1 OR ?2 AND status='pending') ORDER BY created_at,rowid", u.ID, u.Can(auth.ApproveRequests)); err != nil {
		return err
	}
	for _, t := range list {
		k := at{t.Kind, t.TMDB}
		if h, ok := lib[k]; ok {
			t.ID, t.State = h.id, h.state
			continue
		}
		t.Request, t.Declined = open[k], no[k] && open[k] == nil
	}
	return nil
}

func num(s string) int { n, _ := strconv.Atoi(s); return n }
