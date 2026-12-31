package library

import (
	"cachearr/internal/timing"
	"context"
	"strings"

	"cachearr/internal/adapter"
	"cachearr/internal/release"
)

// Wanted is a movie or an episode that's out and wanted, but has no file.
type Wanted struct {
	Kind     string `json:"kind"` // movie or episode
	ID       string `json:"id"`   // of the movie or show
	Title    string `json:"title"`
	Year     int    `json:"year"`
	Season   int    `json:"season"`
	Number   int    `json:"number"`
	Name     string `json:"name,omitempty"`  // of the episode
	Aired    string `json:"aired,omitempty"` // when the episode first aired
	Working  bool   `json:"working"`         // it's being searched for right now
	Note     string `json:"note"`            // why there's no file yet, or how the search is going
	Searched int64  `json:"searchedAt"`      // 0 if never
	Next     int64  `json:"nextAt"`          // 0 for as soon as possible
}

// Wanted lists everything that's missing: movies first, then episodes, each by title.
func (s *Service) Wanted(ctx context.Context) ([]Wanted, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT 'movie',id,title,year,0,0,'','',status='working',note,searched_at,next_at FROM movies WHERE wanted=1 AND link='' AND status IN ('wanted','working') ORDER BY title COLLATE NOCASE,year`)
	if err != nil {
		return nil, err
	}
	out := []Wanted{}
	read := func() error {
		defer rows.Close()
		for rows.Next() {
			var w Wanted
			if err := rows.Scan(&w.Kind, &w.ID, &w.Title, &w.Year, &w.Season, &w.Number, &w.Name, &w.Aired, &w.Working, &w.Note, &w.Searched, &w.Next); err != nil {
				return err
			}
			out = append(out, w)
		}
		return rows.Err()
	}
	if err := read(); err != nil {
		return nil, err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT 'episode',h.id,h.title,h.year,e.season,e.number,e.title,e.aired,COALESCE(s.working IN (0,e.number),0),CASE WHEN s.working IN (0,e.number) THEN s.progress ELSE e.note END,e.searched_at,e.next_at
		FROM episodes e JOIN shows h ON h.id=e.show_id LEFT JOIN seasons s ON s.show_id=e.show_id AND s.number=e.season
		WHERE e.wanted=1 AND e.aside=0 AND e.link='' AND e.air_at<>0 AND e.air_at<=? ORDER BY h.title COLLATE NOCASE,h.year,h.id,e.season=0,e.season,e.number`, s.Now().Unix())
	if err != nil {
		return nil, err
	}
	return out, read()
}

// Blacklist is one page of the releases that aren't used.
type Blacklist struct {
	Counts map[string]int `json:"counts"` // for each kind
	Total  int            `json:"total"`  // that match
	Items  []Avoided      `json:"items"`
	Others bool           `json:"others"` // more than one debrid service is connected
	Waits  [3]int         `json:"waits"`  // how many days a release isn't used after each failure
}

const listPage = 100

// Blacklisted finds releases that aren't used. The kind is "now" for those left alone for a while, "wrong"
// for those a person reported, "good" for those a service refused or removed for good, "open" for the
// first two, which a person can allow again, or "" for all.
func (s *Service) Blacklisted(ctx context.Context, query, kind string, skip int) (*Blacklist, error) {
	const all = `WITH x AS (
		SELECT service,hash,title,reason,until,strikes,struck_at at,CASE until WHEN 0 THEN 'good' ELSE 'now' END kind,'' name,'' actor,0 season,0 number,0 show,'' id
			FROM avoid WHERE title<>'' AND (until=0 OR until>?1 AND strikes>0)
		UNION ALL SELECT '*',w.hash,w.title,'',0,0,w.at,'wrong',COALESCE(m.title,h.title),w.actor,w.season,w.number,h.id IS NOT NULL,w.title_id
			FROM wrong_releases w LEFT JOIN movies m ON m.id=w.title_id LEFT JOIN shows h ON h.id=w.title_id WHERE COALESCE(m.id,h.id) IS NOT NULL) `
	now := s.Now().Unix()
	b := &Blacklist{Counts: map[string]int{"now": 0, "wrong": 0, "good": 0}, Items: []Avoided{},
		Waits: [3]int{s.Timing.Number(timing.Strike1), s.Timing.Number(timing.Strike2), s.Timing.Number(timing.Strike3)}}
	rows, err := s.db.QueryContext(ctx, all+"SELECT kind,COUNT(*) FROM x GROUP BY kind", now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		b.Counts[k] = n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	debrids, err := s.conn.Ready(ctx, adapter.Debrid)
	if err != nil {
		return nil, err
	}
	b.Others = len(debrids) > 1
	where, args := "WHERE (?2='' OR kind=?2 OR ?2='open' AND kind<>'good')", []any{now, kind}
	words := strings.Fields(strings.NewReplacer(".", " ", "_", " ", "-", " ").Replace(query))
	for _, w := range words[:min(len(words), 10)] {
		where += " AND instr(lower(title||' '||reason||' '||name||' '||actor),lower(?))>0"
		args = append(args, w)
	}
	if err := s.db.QueryRowContext(ctx, all+"SELECT COUNT(*) FROM x "+where, args...).Scan(&b.Total); err != nil {
		return nil, err
	}
	list, err := s.db.QueryContext(ctx, all+"SELECT service,hash,title,reason,until,strikes,at,kind,name,actor,season,number,show,id FROM x "+where+" ORDER BY at DESC,hash,service,id,season,number LIMIT ? OFFSET ?", append(args, listPage, max(skip, 0))...)
	if err != nil {
		return nil, err
	}
	defer list.Close()
	for list.Next() {
		var a Avoided
		var name, actor string
		var r release.Ref
		var show bool
		if err := list.Scan(&a.Service, &a.Hash, &a.Title, &a.Reason, &a.Until, &a.Strikes, &a.At, &a.Kind, &name, &actor, &r.Season, &r.Number, &show, &a.For); err != nil {
			return nil, err
		}
		if a.Wrong = a.Kind == "wrong"; a.Wrong {
			if a.For = "movies/" + a.For; show {
				a.For = "shows/" + strings.TrimPrefix(a.For, "movies/")
				name += ", " + strings.ToLower(release.Label([]release.Ref{r}))
			}
			a.Reason = actor + " reported it as wrong for " + name + "."
		}
		b.Items = append(b.Items, a)
	}
	return b, list.Err()
}
