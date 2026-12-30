package library

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/events"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/release"
	"cachearr/internal/tvmaze"
)

const (
	jobShowSearch  = "show.search"
	jobShowDue     = "show.due"
	jobShowRefresh = "show.refresh"
	anySeason      = -1
)

func (s *Service) handleShows() {
	s.queue.Handle(jobShowSearch, func(ctx context.Context, p json.RawMessage) error {
		var a showRequest
		if err := json.Unmarshal(p, &a); err != nil {
			return err
		}
		if err := s.searchShow(ctx, a); !errors.Is(err, ErrNotFound) {
			return err
		}
		return nil // removed since it was queued
	})
	s.queue.Handle(jobShowDue, func(ctx context.Context, _ json.RawMessage) error { return s.showsDue(ctx) })
	s.queue.Handle(jobShowRefresh, func(ctx context.Context, p json.RawMessage) error { return s.refreshShows(ctx, jobs.Now(p)) })
	s.queue.Every(5*time.Minute, jobs.Job{Type: jobShowDue, Key: jobShowDue})
	s.queue.Every(3*time.Hour, jobs.Job{Type: jobShowRefresh, Key: jobShowRefresh})
}

type Show struct {
	ID      string       `json:"id"`
	Profile string       `json:"profile"`
	Kind    string       `json:"kind"`
	Follow  bool         `json:"follow"`
	Keep    int          `json:"keep"` // how many of the latest episodes to keep, 0 for all
	Created int64        `json:"createdAt"`
	Info    adapter.Show `json:"info"`
	Order   string       `json:"order"`           // whose episode numbers it follows
	Apart   string       `json:"apart,omitempty"` // why that isn't the library's

	folder string
}

type Episode struct {
	Season   int       `json:"season"`
	Number   int       `json:"number"`
	Title    string    `json:"title"`
	Overview string    `json:"overview"`
	Aired    string    `json:"aired"`
	AirAt    int64     `json:"airAt"` // when it has finished airing, 0 if unknown
	Runtime  int       `json:"runtime"`
	Wanted   bool      `json:"wanted"`
	Note     string    `json:"note"`
	Searched int64     `json:"searchedAt"`
	Next     int64     `json:"nextAt"`
	Status   string    `json:"status"` // ready, missing, unaired, skipped or old
	Aside    bool      `json:"older"`  // older than the episodes the show keeps
	Pinned   bool      `json:"kept"`   // kept on purpose, however old
	Copy     *Copy     `json:"copy"`
	Backups  []*Backup `json:"backups,omitempty"`
	Better   bool      `json:"better,omitempty"` // something better is being looked for
	Coming   *Coming   `json:"coming,omitempty"`

	misses int
	link   string
	tmdb   string // where TMDB has it, if the show doesn't follow TMDB
}

func (e *Episode) ref() release.Ref { return release.Ref{Season: e.Season, Number: e.Number} }

type Season struct {
	Number   int        `json:"number"`
	Note     string     `json:"note"`
	Progress string     `json:"progress"`
	Working  int        `json:"working"` // the episode being searched for, 0 for the whole season, or -1
	Searched int64      `json:"searchedAt"`
	Episodes []*Episode `json:"episodes"`
	Order    *Order     `json:"order,omitempty"` // if its files may be with the wrong episodes
}

type ShowDetails struct {
	*Show
	Searching bool      `json:"searching"` // for everything that's missing
	Seasons   []*Season `json:"seasons"`
	Look      *Look     `json:"look"`     // for backups
	Target    int       `json:"target"`   // its profile's
	Words     string    `json:"words"`    // the name to search for
	Suspects  []Suspect `json:"suspects"` // backups that likely hold the wrong episode, to ask about
}

const showColumns = "id,profile,kind,follow,keep,created_at,data,folder,numbering,apart"

func scanShow(row interface{ Scan(...any) error }) (*Show, error) {
	x := &Show{}
	var data string
	err := row.Scan(&x.ID, &x.Profile, &x.Kind, &x.Follow, &x.Keep, &x.Created, &data, &x.folder, &x.Order, &x.Apart)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	x.Order = cmp.Or(x.Order, adapter.ByTMDB)
	return x, json.Unmarshal([]byte(data), &x.Info)
}

func (s *Service) show(ctx context.Context, id string) (*Show, error) {
	return scanShow(s.db.QueryRowContext(ctx, "SELECT "+showColumns+" FROM shows WHERE id=?", id))
}

func (s *Service) showList(ctx context.Context, where string, args ...any) ([]*Show, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+showColumns+" FROM shows "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Show{}
	for rows.Next() {
		x, err := scanShow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ListedShow is a show with what the overview needs.
type ListedShow struct {
	*Show
	Added             string   `json:"addedBy"`
	Ready             int      `json:"ready"`
	Missing           int      `json:"missing"`           // aired and wanted, but without a file
	Broken            int      `json:"broken"`            // ready, but the file no longer works
	SpecialsReady     int      `json:"specialsReady"`     // part of Ready
	SpecialsMissing   int      `json:"specialsMissing"`   // part of Missing
	Searching         int      `json:"searching"`         // part of Missing: being searched for right now
	SpecialsSearching int      `json:"specialsSearching"` // part of Searching
	Better            int      `json:"better"`            // ready, but could be better
	Unaired           int      `json:"unaired"`           // wanted, but not out yet
	Working           bool     `json:"working"`
	Next              *Next    `json:"next"`
	Files             []*Alike `json:"files"`
}

// Alike counts a show's files that are the same in what the overview filters by.
type Alike struct {
	Service    string `json:"service"`
	Resolution int    `json:"resolution"`
	Score      int    `json:"score"`
	Count      int    `json:"count"`
}

// Next is a wanted episode that hasn't aired yet.
type Next struct {
	Season int    `json:"season"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	AirAt  int64  `json:"airAt"`
	Aired  string `json:"aired"`
}

func (s *Service) Shows(ctx context.Context) ([]*ListedShow, error) {
	list, err := s.showList(ctx, "ORDER BY title COLLATE NOCASE, year")
	if err != nil {
		return nil, err
	}
	out, byID := make([]*ListedShow, len(list)), map[string]*ListedShow{}
	for n, x := range list {
		x.Info.Overview, x.Info.Tagline, x.Info.Keywords = "", "", nil
		for i := range x.Info.Cast {
			x.Info.Cast[i] = adapter.Person{Name: x.Info.Cast[i].Name}
		}
		out[n] = &ListedShow{Show: x, Files: []*Alike{}}
		byID[x.ID] = out[n]
	}
	better, err := s.improvables(ctx)
	if err != nil {
		return nil, err
	}
	for _, b := range better {
		if x := byID[b.id]; x != nil && !b.spare {
			x.Better += b.files
		}
	}
	now := s.Now().Unix()
	read := func(f func(*sql.Rows) error, q string, args ...any) error {
		rows, err := s.db.QueryContext(ctx, q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := f(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	none := &ListedShow{} // for one added between two queries
	get := func(id string) *ListedShow {
		if x := byID[id]; x != nil {
			return x
		}
		return none
	}
	return out, errors.Join(
		read(func(r *sql.Rows) error {
			var id string
			var ready, missing, specials, lacking, unaired int
			err := r.Scan(&id, &ready, &missing, &specials, &lacking, &unaired)
			x := get(id)
			x.Ready, x.Missing, x.SpecialsReady, x.SpecialsMissing, x.Unaired = ready, missing, specials, lacking, unaired
			return err
		}, "SELECT show_id, SUM(link<>''), SUM(link='' AND wanted=1 AND aside=0 AND air_at<>0 AND air_at<=?1), SUM(link<>'' AND season=0), SUM(link='' AND wanted=1 AND aside=0 AND air_at<>0 AND air_at<=?1 AND season=0), SUM(link='' AND wanted=1 AND aside=0 AND (air_at>?1 OR air_at=0 AND season>0)) FROM episodes GROUP BY show_id", now),
		read(func(r *sql.Rows) error {
			var id string
			x := &Next{}
			err := r.Scan(&id, &x.Season, &x.Number, &x.Title, &x.AirAt, &x.Aired)
			if get(id).Next == nil {
				get(id).Next = x
			}
			return err
		}, "SELECT show_id,season,number,title,air_at,aired FROM episodes WHERE wanted=1 AND link='' AND air_at>? ORDER BY air_at,season,number", now),
		read(func(r *sql.Rows) error {
			var id string
			var n int
			err := r.Scan(&id, &n)
			get(id).Broken = n
			return err
		}, "SELECT show_id,COUNT(*) FROM episode_copies WHERE current=1 AND health IN ('broken','wrong') GROUP BY show_id"),
		read(func(r *sql.Rows) error {
			var id, title string
			f := &Alike{}
			err := r.Scan(&id, &f.Service, &title, &f.Score, &f.Count)
			f.Resolution = release.Parse(title).Resolution
			x := get(id)
			x.Files = append(x.Files, f)
			return err
		}, "SELECT show_id,service,title,score,COUNT(*) FROM episode_copies WHERE current=1 GROUP BY show_id,service,title,score"),
		read(func(r *sql.Rows) error {
			var id string
			var all, specials int
			err := r.Scan(&id, &all, &specials)
			x := get(id)
			x.Working, x.Searching, x.SpecialsSearching = true, min(all, x.Missing), min(specials, x.SpecialsMissing)
			return err
		}, `SELECT s.show_id, COUNT(e.number), COALESCE(SUM(e.season=0),0) FROM seasons s LEFT JOIN episodes e ON e.show_id=s.show_id AND e.season=s.number AND s.working IN (0,e.number)
			AND e.link='' AND e.wanted=1 AND e.aside=0 AND e.air_at<>0 AND e.air_at<=? WHERE s.working>=0 GROUP BY s.show_id`, now),
		read(func(r *sql.Rows) error {
			var id, who string
			err := r.Scan(&id, &who)
			get(id).Added = who
			return err
		}, "SELECT ref,actor FROM events WHERE ref<>'' AND action IN ('show.added','show.imported')"))
}

const copyColumns = "service,title,hash,size,score,points,manual,linked_at,target"

func (s *Service) episodes(ctx context.Context, id string) ([]*Season, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT number,note,progress,working,searched_at FROM seasons WHERE show_id=? ORDER BY number=0, number", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Season{}
	byNumber := map[int]*Season{}
	for rows.Next() {
		x := &Season{Episodes: []*Episode{}}
		if err := rows.Scan(&x.Number, &x.Note, &x.Progress, &x.Working, &x.Searched); err != nil {
			return nil, err
		}
		out, byNumber[x.Number] = append(out, x), x
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT e.season,e.number,e.title,e.overview,e.aired,e.air_at,e.runtime,e.wanted,e.note,e.misses,e.aside,e.pinned,e.searched_at,e.next_at,e.link,
		COALESCE(c.service,''),COALESCE(c.title,''),COALESCE(c.hash,''),COALESCE(c.size,0),COALESCE(c.score,0),COALESCE(c.points,'[]'),COALESCE(c.manual,0),COALESCE(c.linked_at,0),COALESCE(c.target,''),COALESCE(c.health,''),COALESCE(c.trouble,''),COALESCE(c.ok_at,0),COALESCE(c.parts,''),COALESCE(c.sure,0),COALESCE(c.seconds,0),COALESCE(c.doubt,''),COALESCE(c.service_id,''),COALESCE(c.named,'')
		FROM episodes e LEFT JOIN episode_copies c ON c.show_id=e.show_id AND c.season=e.season AND c.number=e.number AND c.current=1
		WHERE e.show_id=? ORDER BY e.season,e.number`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := s.Now().Unix()
	for rows.Next() {
		e, c := &Episode{}, &Copy{}
		var points, parts string
		if err := rows.Scan(&e.Season, &e.Number, &e.Title, &e.Overview, &e.Aired, &e.AirAt, &e.Runtime, &e.Wanted, &e.Note, &e.misses, &e.Aside, &e.Pinned, &e.Searched, &e.Next, &e.link,
			&c.Service, &c.Title, &c.Hash, &c.Size, &c.Score, &points, &c.Manual, &c.LinkedAt, &c.target, &c.Health, &c.Trouble, &c.ReadAt, &parts, &c.sure, &c.Seconds, &c.Doubt, &c.serviceID, &c.named); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(points), &c.Points); err != nil {
			return nil, err
		}
		if c.parts = unpacked(parts); len(c.parts) > 1 {
			c.Files = len(c.parts)
		}
		switch {
		case e.link != "":
			e.Status, e.Copy = "ready", c
		case !e.Wanted:
			e.Status = "skipped"
		case e.Aside:
			e.Status = "old"
		case e.AirAt == 0 || e.AirAt > now:
			e.Status = "unaired"
		default:
			e.Status = "missing"
		}
		if x := byNumber[e.Season]; x != nil {
			x.Episodes = append(x.Episodes, e)
		}
	}
	return out, rows.Err()
}

func (s *Service) ShowDetails(ctx context.Context, id string) (*ShowDetails, error) {
	x, err := s.show(ctx, id)
	if err != nil {
		return nil, err
	}
	d := &ShowDetails{Show: x, Words: x.names()[0]}
	s.mu.Lock()
	d.Searching = s.whole[id]
	if l, ok := s.looks[id]; ok {
		d.Look = &l
	}
	s.mu.Unlock()
	if d.Seasons, err = s.episodes(ctx, id); err != nil {
		return nil, err
	}
	coming, err := s.awaited(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, season := range d.Seasons {
		for _, e := range season.Episodes {
			if e.Status == "missing" {
				e.Coming = coming[e.ref()]
			}
		}
	}
	series := s.series(ctx, x, d.Seasons)
	odd := orders(series, d.Seasons)
	for _, season := range d.Seasons {
		for _, e := range season.Episodes {
			if e.Copy != nil && e.Copy.Doubt != "" && e.Copy.target != "" {
				e.Copy.File, e.Copy.Readings = filepath.Base(e.Copy.target), readings(series, d.Seasons, e.Copy.target)
			}
		}
	}
	for _, season := range d.Seasons {
		season.Order = odd[season.Number]
	}
	list, err := s.backups(ctx, "b.title_id=?", id)
	if err != nil {
		return nil, err
	}
	p, _, err := s.findProfile(ctx, d.Profile)
	if err != nil {
		return nil, err
	}
	d.Target = p.Target
	if d.Suspects, err = s.suspects(ctx, id); err != nil {
		return nil, err
	}
	byRef := map[release.Ref][]*Backup{}
	for _, b := range list {
		byRef[b.ref] = append(byRef[b.ref], b)
	}
	for _, x := range d.Seasons {
		for _, e := range x.Episodes {
			if e.Copy == nil {
				continue
			}
			e.Better = short(e.Copy, p, s.gain(1)) && e.Status != "old"
			e.Backups = byRef[e.ref()]
			for _, b := range e.Backups {
				b.Same = b.hash == e.Copy.Hash
			}
		}
	}
	return d, nil
}

// ShowResult is a release from the latest search of a season or episode.
type ShowResult struct {
	Result
	Covers string `json:"covers"`
}

// ShowResults returns the latest search of one episode, or of a whole season when number is 0.
func (s *Service) ShowResults(ctx context.Context, id string, season, number int) ([]ShowResult, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT hash,title,indexer,size,score,points,service,reason,covers,untried FROM episode_results WHERE show_id=? AND season=? AND number=? ORDER BY place", id, season, number)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ShowResult{}
	for rows.Next() {
		var r ShowResult
		var points string
		if err := rows.Scan(&r.Hash, &r.Title, &r.Indexer, &r.Size, &r.Score, &points, &r.Service, &r.Reason, &r.Covers, &r.Untried); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(points), &r.Points); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SeasonResultsFor lists what the latest search of a season found that includes one episode.
func (s *Service) SeasonResultsFor(ctx context.Context, id string, season, number int) ([]ShowResult, error) {
	x, err := s.show(ctx, id)
	if err != nil {
		return nil, err
	}
	all, err := s.episodes(ctx, id)
	if err != nil {
		return nil, err
	}
	list, err := s.ShowResults(ctx, id, season, 0)
	if err != nil {
		return nil, err
	}
	series := s.series(ctx, x, all)
	return slices.DeleteFunc(list, func(r ShowResult) bool {
		return !slices.Contains(series.Holds(r.Title), release.Ref{Season: season, Number: number})
	}), nil
}

type FoundShow struct {
	adapter.Show
	ID string `json:"id,omitempty"`
}

func (s *Service) haveShows(ctx context.Context, list []adapter.Show) ([]FoundShow, error) {
	out := []FoundShow{}
	for _, x := range list {
		f := FoundShow{Show: x}
		if err := s.db.QueryRowContext(ctx, "SELECT id FROM shows WHERE tmdb_id=?", x.TMDB).Scan(&f.ID); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

func (s *Service) LookupShows(ctx context.Context, query string) ([]FoundShow, error) {
	query = strings.TrimSpace(query)
	if query == "" || len(query) > 200 {
		return []FoundShow{}, nil
	}
	meta, err := s.metadata(ctx)
	if err != nil {
		return nil, err
	}
	list, err := meta.SearchShows(ctx, query)
	if err != nil {
		return nil, explain(err)
	}
	return s.haveShows(ctx, list)
}

func (s *Service) RelatedShows(ctx context.Context, id string) ([]FoundShow, error) {
	x, err := s.show(ctx, id)
	if err != nil {
		return nil, err
	}
	key := -x.Info.TMDB // movies use the positive numbers
	s.mu.Lock()
	l, ok := s.related[key]
	s.mu.Unlock()
	if !ok || s.Now().Sub(l.at) > 12*time.Hour {
		meta, err := s.metadata(ctx)
		if err != nil {
			return nil, err
		}
		l = lists{at: s.Now()}
		if l.shows, err = meta.RecommendedShows(ctx, x.Info.TMDB); err != nil {
			return nil, explain(err)
		}
		s.mu.Lock()
		if len(s.related) >= 500 {
			clear(s.related)
		}
		s.related[key] = l
		s.mu.Unlock()
	}
	return s.haveShows(ctx, l.shows)
}

// fetched is what other sites say about a show. Its info is nil if TMDB doesn't have it.
type fetched struct {
	info   *adapter.Show
	list   []*Episode                   // in the order that was asked for
	ties   map[release.Ref]release.Hold // from TheTVDB's episodes to TMDB's, if that's the order
	others []*adapter.Order             // to tell what downloads are
	order  string
	apart  string // why it's another order than the one asked for
}

// fetchShow gets a show with its episodes, and notes other shows of the same name.
func (s *Service) fetchShow(ctx context.Context, meta adapter.MetadataSource, tmdb int, order string) (*fetched, error) {
	info, list, err := meta.Show(ctx, tmdb)
	if err != nil {
		return nil, err
	}
	if info == nil || info.Title == "" {
		return &fetched{}, nil
	}
	same, err := meta.SearchShows(ctx, info.Title)
	if err != nil {
		return nil, err
	}
	info.Leading = true
	for _, x := range same {
		if x.TMDB != info.TMDB && release.Key(x.Title) == release.Key(info.Title) {
			n := &adapter.Namesake{Year: x.Year, Votes: x.Votes, First: x.First}
			if len(info.Namesakes) < 10 { // a very common name isn't worth more questions
				if n, err = meta.Namesake(ctx, x.TMDB); err != nil {
					return nil, err
				} else if n == nil {
					continue
				}
			}
			info.Namesakes = append(info.Namesakes, *n)
			info.Leading = info.Leading && info.Votes >= x.Votes
		}
	}
	times := map[[2]int]tvmaze.Airing{}
	var maze *adapter.Order
	if s.Times != nil {
		aired, err := s.Times(ctx, info.TVDB, info.IMDB)
		if err != nil {
			s.log.Warn("could not get air times, so dates are used", "error", err)
		} else {
			maze = &adapter.Order{Source: "TVmaze", Name: "Aired order", Aired: true}
		}
		for _, a := range aired {
			times[[2]int{a.Season, a.Number}] = a
			maze.Episodes = append(maze.Episodes, adapter.Numbered{Season: a.Season, Number: a.Number, Title: a.Title, Aired: a.Aired, Runtime: a.Runtime})
		}
	}
	f := &fetched{info: info, order: adapter.ByTMDB, others: []*adapter.Order{maze}}
	add := func(e adapter.Episode, at string) {
		x := &Episode{Season: e.Season, Number: e.Number, Title: e.Title, Overview: e.Overview, Aired: e.Aired, Runtime: e.Runtime, tmdb: at}
		x.AirAt = airs(e, times[[2]int{e.Season, e.Number}], info.Runtime)
		f.list = append(f.list, x)
	}
	if order == adapter.ByTVDB {
		theirs, err := s.listed(ctx, info)
		if err != nil {
			return nil, err
		}
		if len(theirs) > 0 {
			f.order, f.ties = adapter.ByTVDB, tieTo(info, list, theirs)
			f.others = append(f.others, asOrder(list))
			by := map[release.Ref]adapter.Episode{}
			for _, e := range list {
				by[release.Ref{Season: e.Season, Number: e.Number}] = e
			}
			for _, e := range theirs {
				at := ""
				if h, ok := f.ties[release.Ref{Season: e.Season, Number: e.Number}]; ok {
					x := by[h.Refs[0]]
					at = fmt.Sprintf("%d.%d", x.Season, x.Number)
					e.Overview, e.Aired, e.Runtime = cmp.Or(e.Overview, x.Overview), cmp.Or(e.Aired, x.Aired), cmp.Or(e.Runtime, x.Runtime)
					if e.Title == "" {
						if e.Title = x.Title; h.Of > 0 {
							e.Title += fmt.Sprintf(" (%d)", h.Part)
						}
					}
				}
				add(e, at)
			}
			return f, nil
		}
		f.apart = "TheTVDB doesn't have this show."
	}
	for _, e := range list {
		add(e, "")
	}
	return f, nil
}

// airs works out when an episode has finished airing. With only a date, it waits until that day
// is over in the Americas, because the evening's broadcasts come last.
func airs(e adapter.Episode, a tvmaze.Airing, runtime int) int64 {
	d, err := time.Parse(day, e.Aired)
	if err != nil {
		return 0
	}
	// The two sites sometimes number episodes differently, so the dates have to agree.
	if gap := a.Starts.Sub(d); !a.Starts.IsZero() && gap > -36*time.Hour && gap < 60*time.Hour {
		for _, n := range []int{a.Runtime, e.Runtime, runtime, 60} {
			if n > 0 {
				return a.Starts.Add(time.Duration(n) * time.Minute).Unix()
			}
		}
	}
	return d.Add(30 * time.Hour).Unix()
}

// NewShow is what a person chooses when adding a show.
type NewShow struct {
	TMDB    int    `json:"tmdbId"`
	Profile string `json:"profile"`
	Get     string `json:"get"`  // all, new, first, latest or none
	Keep    int    `json:"keep"` // or 0 for every episode

	// For a show from another app: what to get in place of Get, and whether to follow it.
	Want     func(season, number int, aired string) bool `json:"-"`
	Follow   bool                                        `json:"-"`
	Imported bool                                        `json:"-"`
}

// Gettable reports whether that's a way to say which episodes to get.
func Gettable(get string) bool {
	return slices.Contains([]string{"all", "new", "first", "latest", "none"}, get)
}

func (s *Service) AddShow(ctx context.Context, actor string, n NewShow) (*Show, error) {
	if err := checkKeep(n.Keep); err != nil {
		return nil, err
	}
	bad := integrations.FieldErrors{}
	if _, ok, err := s.findProfile(ctx, n.Profile); err != nil {
		return nil, err
	} else if !ok {
		bad["profile"] = "Choose a quality."
	}
	if n.Want == nil && !Gettable(n.Get) {
		bad["get"] = "Choose which episodes to get."
	}
	if len(bad) > 0 {
		return nil, bad
	}
	meta, err := s.metadata(ctx)
	if err != nil {
		return nil, err
	}
	order, err := s.Order(ctx)
	if err != nil {
		return nil, err
	}
	f, err := s.fetchShow(ctx, meta, n.TMDB, order)
	if err != nil {
		return nil, explain(err)
	}
	info, list := f.info, f.list
	if info == nil {
		return nil, &Stop{"TMDB doesn't have that show any more."}
	}
	now, latest := s.Now().Unix(), 1
	for _, e := range list {
		if e.AirAt != 0 && e.AirAt <= now {
			latest = max(latest, e.Season)
		}
	}
	for _, e := range list {
		switch n.Get {
		case "":
			e.Wanted = n.Want(e.Season, e.Number, e.Aired)
		case "all":
			e.Wanted = e.Season > 0
		case "new":
			e.Wanted = e.Season > 0 && (e.AirAt == 0 || e.AirAt > now)
		case "first":
			e.Wanted = e.Season == 1
		case "latest":
			e.Wanted = e.Season >= latest
		}
	}
	event, priority := "show.added", 5
	if n.Imported {
		event, priority = "show.imported", importPriority
	}
	id := rand.Text()
	data, _ := json.Marshal(info)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	r, err := tx.ExecContext(ctx, "INSERT INTO shows(id,tmdb_id,title,year,data,profile,kind,follow,keep,refreshed_at,created_at,numbering,apart) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING",
		id, info.TMDB, info.Title, info.Year, string(data), n.Profile, release.KindOf(info), n.Get != "first" && n.Get != "none" && (n.Get != "" || n.Follow), n.Keep, now, now, stored(f.order), f.apart)
	if err != nil {
		return nil, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return nil, &Stop{info.Title + " is already in your library."}
	}
	for _, e := range list {
		if err := saveEpisode(ctx, tx, id, e); err != nil {
			return nil, err
		}
	}
	if err := events.AddFor(ctx, tx, id, actor, event, info.Title, ""); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if err := s.setAside(ctx, s.db, id); err != nil {
		return nil, err
	}
	s.saveOrders(ctx, id, f.others)
	s.hub.Publish(ShowTopic)
	if n.Get != "none" {
		if err := s.enqueueShow(ctx, showRequest{ID: id, Season: anySeason}, priority); err != nil {
			return nil, err
		}
	}
	return s.show(ctx, id)
}

// saveEpisode adds an episode or renews its details, leaving what the person chose alone.
func saveEpisode(ctx context.Context, tx *sql.Tx, id string, e *Episode) error {
	if _, err := tx.ExecContext(ctx, "INSERT INTO seasons(show_id,number) VALUES(?,?) ON CONFLICT DO NOTHING", id, e.Season); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO episodes(show_id,season,number,title,overview,aired,air_at,runtime,wanted,tmdb) VALUES(?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT DO UPDATE SET title=excluded.title, overview=excluded.overview, aired=excluded.aired, runtime=excluded.runtime, tmdb=excluded.tmdb,
		next_at=CASE WHEN air_at<>excluded.air_at AND link='' THEN 0 ELSE next_at END, air_at=excluded.air_at`,
		id, e.Season, e.Number, e.Title, e.Overview, e.Aired, e.AirAt, e.Runtime, e.Wanted, e.tmdb)
	return err
}

// ShowChange holds only the choices being changed.
type ShowChange struct {
	Profile *string `json:"profile"`
	Kind    *string `json:"kind"`
	Follow  *bool   `json:"follow"`
	Keep    *int    `json:"keep"`
}

func (s *Service) ChangeShow(ctx context.Context, actor, id string, c ShowChange) (*Show, error) {
	x, err := s.show(ctx, id)
	if err != nil {
		return nil, err
	}
	set := func(action, detail, column string, v any) error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx, "UPDATE shows SET "+column+"=? WHERE id=?", v, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE episodes SET next_at=0 WHERE show_id=? AND link=''", id); err != nil {
			return err
		}
		if err := events.AddFor(ctx, tx, id, actor, action, x.Info.Title, detail); err != nil {
			return err
		}
		return tx.Commit()
	}
	if c.Profile != nil && *c.Profile != x.Profile {
		p, ok, err := s.findProfile(ctx, *c.Profile)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, integrations.FieldErrors{"profile": "Choose a quality."}
		}
		if err := set("movie.profile_changed", p.Name, "profile", p.ID); err != nil {
			return nil, err
		}
	}
	if c.Kind != nil && *c.Kind != x.Kind {
		names := map[string]string{"standard": "season and episode", "daily": "date", "anime": "running number"}
		if names[*c.Kind] == "" {
			return nil, integrations.FieldErrors{"kind": "Choose how episodes are numbered."}
		}
		if err := set("show.kind_changed", names[*c.Kind], "kind", *c.Kind); err != nil {
			return nil, err
		}
	}
	if c.Keep != nil && *c.Keep != x.Keep {
		if err := checkKeep(*c.Keep); err != nil {
			return nil, err
		}
		if err := set("show.keep_changed", keepText(*c.Keep), "keep", *c.Keep); err != nil {
			return nil, err
		}
	}
	if c.Follow != nil && *c.Follow != x.Follow {
		action := "show.unfollowed"
		if *c.Follow {
			action = "show.followed"
		}
		if err := set(action, "", "follow", *c.Follow); err != nil {
			return nil, err
		}
	}
	if err := s.setAside(ctx, s.db, id); err != nil {
		return nil, err
	}
	s.hub.Publish(ShowTopic)
	if err := s.enqueueShow(ctx, showRequest{ID: id, Season: anySeason}, 5); err != nil {
		return nil, err
	}
	return s.show(ctx, id)
}

// Want chooses whether Cachearr should get an episode, or a whole season when number is 0.
// Files that are already linked stay either way.
func (s *Service) Want(ctx context.Context, actor, id string, season, number int, on bool) error {
	x, err := s.show(ctx, id)
	if err != nil {
		return err
	}
	if number > 0 && x.Keep > 0 {
		if err := s.setAside(ctx, s.db, id); err != nil {
			return err
		}
		list, err := s.episodes(ctx, id)
		if err != nil {
			return err
		}
		for _, y := range list {
			for _, e := range y.Episodes {
				switch {
				case e.Season != season || e.Number != number:
				case on && e.Aside:
					return s.pin(ctx, actor, x, e)
				case !on && e.Pinned:
					return s.unpin(ctx, actor, x, e)
				}
			}
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// A season's own choice leaves episodes kept on purpose alone.
	r, err := tx.ExecContext(ctx, `UPDATE episodes SET wanted=?1, pinned=pinned AND ?1, next_at=0, note=CASE WHEN link='' THEN '' ELSE note END
		WHERE show_id=?2 AND season=?3 AND (?4=0 OR number=?4) AND wanted<>?1 AND (?1 OR pinned=0 OR ?5=0)`, on, id, season, number, x.Keep)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return nil
	}
	action := "show.unwanted"
	if on {
		action = "show.wanted"
	}
	if err := events.AddAbout(ctx, tx, id, part(release.Ref{Season: season, Number: number}), actor, action, x.Info.Title, wantLabel(season, number)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := s.setAside(ctx, s.db, id); err != nil {
		return err
	}
	s.hub.Publish(ShowTopic)
	if on {
		return s.enqueueShow(ctx, showRequest{ID: id, Season: anySeason}, 5)
	}
	return nil
}

// RemoveShow takes a show out of the library, deleting only links and files Cachearr made.
func (s *Service) RemoveShow(ctx context.Context, actor, id string) error {
	ctx, release, err := s.claim(ctx, id, true)
	if err != nil {
		return err
	}
	defer release()
	x, err := s.show(ctx, id)
	if err != nil {
		return err
	}
	list, err := s.episodes(ctx, id)
	if err != nil {
		return err
	}
	folders := map[string]bool{}
	var gone []string
	for _, season := range list {
		for _, e := range season.Episodes {
			if e.link == "" {
				continue
			}
			if err := unlinkEpisode(e.link); err != nil {
				s.log.Error("could not remove a link", "path", e.link, "error", err)
				return &Stop{"Cachearr couldn't remove this show's links. Check that its folder can still be reached."}
			}
			gone = append(gone, e.link)
			folders[filepath.Dir(e.link)] = true
		}
	}
	s.dropSubtitles(ctx, gone...)
	for f := range folders {
		os.Remove(f) // only succeeds if it's empty
	}
	if x.folder != "" {
		for _, n := range []string{"tvshow.nfo", "poster.jpg", "fanart.jpg"} {
			os.Remove(filepath.Join(x.folder, n))
		}
		os.Remove(x.folder)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM coming WHERE title_id=?", id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM shows WHERE id=?", id); err != nil {
		return err
	}
	if err := events.AddFor(ctx, tx, id, actor, "show.removed", x.Info.Title, ""); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.hub.Publish(ShowTopic)
	if len(folders) > 0 {
		s.tell(ctx, id, x.folder)
	}
	return nil
}

// unlinkEpisode removes a link and the details file beside it.
func unlinkEpisode(link string) error {
	if err := unlinkAll(link); err != nil {
		return err
	}
	os.Remove(details(link))
	return nil
}

func details(link string) string { return strings.TrimSuffix(link, filepath.Ext(link)) + ".nfo" }

// showsDue queues shows with an episode whose search has come.
func (s *Service) showsDue(ctx context.Context) error {
	if err := s.setAside(ctx, s.db, ""); err != nil {
		return err
	}
	now := s.Now().Unix()
	rows, err := s.db.QueryContext(ctx, "SELECT show_id FROM episodes WHERE wanted=1 AND aside=0 AND link='' AND air_at<>0 AND air_at<=? AND next_at<=? GROUP BY show_id ORDER BY MIN(next_at) LIMIT 20", now, now)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.enqueueShow(ctx, showRequest{ID: id, Season: anySeason}, 0); err != nil {
			return err
		}
	}
	jobs.Say(ctx, searching(len(ids), "show"))
	// Put right anything a crash left marked as being worked on.
	s.mu.Lock()
	defer s.mu.Unlock()
	stuck, err := s.showList(ctx, "WHERE id IN (SELECT show_id FROM seasons WHERE working>=0)")
	if err != nil {
		return err
	}
	for _, x := range stuck {
		if s.busy[x.ID] == nil {
			if _, err := s.db.ExecContext(ctx, "UPDATE seasons SET working=-1, progress='' WHERE show_id=? AND working>=0", x.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// refreshShows looks for new episodes and dates: twice a day for running shows, monthly for the rest.
// When a person asks for it, all shows have their turn, except those that just had it.
func (s *Service) refreshShows(ctx context.Context, all bool) error {
	now := s.Now()
	start := time.Now()
	list, err := s.showList(ctx, "WHERE refreshed_at<? OR refreshed_at<? AND json_extract(data,'$.stage') NOT IN ('Ended','Canceled') ORDER BY refreshed_at LIMIT 40", now.AddDate(0, 0, -30).Unix(), now.Add(-12*time.Hour).Unix())
	if all {
		list, err = s.showList(ctx, "WHERE refreshed_at<? ORDER BY refreshed_at", now.Add(-10*time.Minute).Unix())
	}
	if err != nil || len(list) == 0 {
		jobs.Say(ctx, nothingDue)
		return err
	}
	meta, err := s.metadata(ctx)
	if err != nil {
		jobs.Trouble(ctx, noMetadata, metadataPage)
		return nil
	}
	order, err := s.Order(ctx)
	if err != nil {
		return err
	}
	looked, changed := 0, 0
	for _, x := range list {
		if looked > 0 && time.Since(start) > 6*time.Minute { // the rest is next time's
			break
		}
		n, err := s.renewShow(ctx, meta, x.ID, false)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		looked++
		if n != nil && (n.Changed || n.Added+n.Updated > 0) {
			changed++
		}
		// A new show may not have been on TheTVDB yet. Without files, nobody notices that it changes.
		if x.Order != order && x.Apart != "" && x.folder == "" {
			if _, err := s.switchShow(ctx, "", x.ID, order); err != nil && ctx.Err() != nil {
				return err
			}
		}
	}
	jobs.Say(ctx, updated(looked, "show", changed))
	return nil
}

func (s *Service) renewShow(ctx context.Context, meta adapter.MetadataSource, id string, asked bool) (*News, error) {
	ctx, done, err := s.claim(ctx, id, false)
	if err != nil {
		return nil, err
	}
	defer done()
	x, err := s.show(ctx, id)
	if err != nil {
		return nil, err
	}
	f, err := s.renewed(ctx, meta, x)
	if err != nil {
		return nil, err
	}
	info, list := f.info, f.list
	now := s.Now().Unix()
	if info == nil { // gone from TMDB: keep what's there
		_, err := s.db.ExecContext(ctx, "UPDATE shows SET refreshed_at=? WHERE id=?", now, id)
		return &News{gone: true}, err
	}
	if x.Info.Listed != "" {
		retitle(&info.Title, &info.Listed, &info.Aliases, x.Info.Title)
	}
	before, err := s.episodes(ctx, id)
	if err != nil {
		return nil, err
	}
	n := &News{Changed: !sameShow(*info, x.Info), folder: x.folder}
	if len(list) > 0 {
		n.Added, n.Updated = compare(before, list)
	}
	data, _ := json.Marshal(info)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	r, err := tx.ExecContext(ctx, "UPDATE shows SET data=?, title=?, year=?, refreshed_at=?, apart=? WHERE id=?", string(data), info.Title, info.Year, now, f.apart, id)
	if err != nil {
		return nil, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	// Episodes TMDB dropped go, unless they have a file. An empty answer is taken for a mistake.
	if len(list) > 0 {
		keep := make([]string, len(list))
		for i, e := range list {
			keep[i] = fmt.Sprintf("%d.%d", e.Season, e.Number)
			e.Wanted = x.Follow && e.Season > 0
			if err := saveEpisode(ctx, tx, id, e); err != nil {
				return nil, err
			}
		}
		b, _ := json.Marshal(keep)
		if _, err := tx.ExecContext(ctx, "DELETE FROM episodes WHERE show_id=? AND link='' AND season||'.'||number NOT IN (SELECT value FROM json_each(?))", id, string(b)); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM seasons WHERE show_id=?1 AND number NOT IN (SELECT season FROM episodes WHERE show_id=?1)", id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.saveOrders(ctx, id, f.others)
	s.askOrders(ctx, meta, id, info)
	s.hub.Publish(ShowTopic)
	if x.folder != "" {
		changed := fmt.Sprint(*info) != fmt.Sprint(x.Info)
		if x.Info = *info; changed || asked {
			s.dressShow(ctx, x)
		}
		s.dressEpisodes(ctx, id)
	}
	return n, nil
}
