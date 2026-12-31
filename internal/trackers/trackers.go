// Package trackers talks to the sites and apps where people keep what they watched.
package trackers

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"cachearr/internal/adapter"
	lists "cachearr/internal/mdblist"
	"cachearr/internal/remote"
)

// NewRegistry has every tracker, apart from the services an admin connects.
func NewRegistry(dev map[string]string) *adapter.Registry {
	r := adapter.NewRegistry()
	Register(r, dev)
	return r
}

// Register adds every tracker. Dev replaces addresses for tests.
func Register(r *adapter.Registry, dev map[string]string) {
	add := func(typ, name, about string, fields []adapter.Field, open func(adapter.Values) adapter.TrackerService) {
		r.Register(adapter.Definition{Kind: adapter.Tracker, Type: typ, Name: name, Description: about, Fields: fields,
			New: func(v adapter.Values) (adapter.Service, error) { return open(v), nil }})
	}
	address := func(where string) adapter.Field {
		return adapter.Field{Key: "url", Label: "Address", Type: adapter.URL, Required: true, Default: where}
	}
	add("mdblist", "MDBList", "A site for lists and ratings that also keeps what you watched.", []adapter.Field{
		{Key: "api_key", Label: "API key", Type: adapter.Secret, Required: true, Help: "On MDBList, open Preferences and look for API Access.", Link: "https://mdblist.com/preferences/"},
	}, func(v adapter.Values) adapter.TrackerService {
		base := cmp.Or(dev["mdblist"], lists.Address)
		return &mdblist{base: open(nil), c: remote.New("MDBList", base, false, nil), key: v["api_key"]}
	})
	add("scrob", "Scrob", "A tracker you run yourself.", []adapter.Field{address("http://scrob:7330"),
		{Key: "api_key", Label: "API key", Type: adapter.Secret, Required: true, Help: "In Scrob, open Settings and copy your API key."},
	}, func(v adapter.Values) adapter.TrackerService {
		return &scrob{base: open(nil), c: remote.New("Scrob", v["url"], true, remote.Header("X-Api-Key", v["api_key"]))}
	})
	if id := simklApp(dev); id != "" {
		add(Simkl, "Simkl", "A site and an app for keeping track of movies, TV and anime.", nil, func(v adapter.Values) adapter.TrackerService {
			return newSimkl(dev, id, v)
		})
	}
	add("yamtrack", "Yamtrack", "A tracker you run yourself.", []adapter.Field{address("http://yamtrack:8000"),
		{Key: "token", Label: "Token", Type: adapter.Secret, Required: true, Help: "In Yamtrack, open Settings, then Integrations, and copy your token. Yamtrack also needs API_ENABLED=True among its settings in Docker."},
	}, func(v adapter.Values) adapter.TrackerService {
		return &yamtrack{base: open(nil), c: remote.New("Yamtrack", v["url"], true, remote.Header("X-API-Key", v["token"]))}
	})
}

// base has what most of them share.
type base struct{ renewed adapter.Values }

func open(v adapter.Values) base        { return base{v} }
func (b *base) Renewed() adapter.Values { return b.renewed }

type accounted interface {
	Account(context.Context) (string, error)
}

func check(ctx context.Context, t accounted) adapter.Health {
	if _, err := t.Account(ctx); err != nil {
		return remote.Failed(err.Error(), "")
	}
	return adapter.Health{State: adapter.OK, Message: "Connected"}
}

func same(stamp string, at int64) bool {
	t, err := time.Parse(time.RFC3339, stamp)
	return err == nil && t.Unix() == at
}

func day(at int64) string { return time.Unix(at, 0).UTC().Format(time.RFC3339) }

// refused is what a wrong key looks like.
func refused(name string) error {
	return &remote.Outage{Message: name + " didn't accept the key. Copy it again, or make a new one there."}
}

// need is remote's, with every answer that means a wrong key in the same words.
func need(c *remote.Client, status int, err error) error {
	if err == nil && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
		return refused(c.Name)
	}
	return c.Need(status, err)
}

func missing(name string, x adapter.Seen) error {
	if x.Episode {
		return &adapter.Unlisted{Message: name + " doesn't have this episode."}
	}
	return &adapter.Unlisted{Message: name + " doesn't have this movie."}
}

// Lists as MDBList and Simkl take them, and as they send back what they don't know.
type ids struct {
	TMDB int `json:"tmdb"`
}
type episode struct {
	Number int    `json:"number"`
	At     string `json:"watched_at,omitempty"`
}
type season struct {
	Number   int       `json:"number"`
	Episodes []episode `json:"episodes"`
}
type title struct {
	IDs     ids      `json:"ids"`
	At      string   `json:"watched_at,omitempty"`
	TMDB    bool     `json:"use_tmdb_seasons,omitempty"`
	Seasons []season `json:"seasons,omitempty"`
}
type history struct {
	Movies []title `json:"movies,omitempty"`
	Shows  []title `json:"shows,omitempty"`
}

func bundle(list []adapter.Seen, simkl bool) history {
	h := history{}
	at := map[int]int{}
	for _, x := range list {
		if !x.Episode {
			h.Movies = append(h.Movies, title{IDs: ids{x.TMDB}, At: dated(x.At, simkl)})
			continue
		}
		n, ok := at[x.TMDB]
		if !ok {
			n = len(h.Shows)
			at[x.TMDB] = n
			h.Shows = append(h.Shows, title{IDs: ids{x.TMDB}, TMDB: simkl})
		}
		s := &h.Shows[n]
		i := 0
		for ; i < len(s.Seasons) && s.Seasons[i].Number != x.Season; i++ {
		}
		if i == len(s.Seasons) {
			s.Seasons = append(s.Seasons, season{Number: x.Season})
		}
		s.Seasons[i].Episodes = append(s.Seasons[i].Episodes, episode{x.Number, dated(x.At, simkl)})
	}
	return h
}

// answers goes through what a site says it doesn't know.
func (h history) answers(name string, list []adapter.Seen) []error {
	out := make([]error, len(list))
	for i, x := range list {
		if x.Episode {
			for _, t := range h.Shows {
				if t.IDs.TMDB == x.TMDB && t.has(x) {
					out[i] = missing(name, x)
				}
			}
		}
		for _, t := range h.Movies {
			if !x.Episode && t.IDs.TMDB == x.TMDB {
				out[i] = missing(name, x)
			}
		}
	}
	return out
}

func (t title) has(x adapter.Seen) bool {
	if len(t.Seasons) == 0 {
		return true
	}
	for _, s := range t.Seasons {
		if s.Number != x.Season {
			continue
		}
		if len(s.Episodes) == 0 {
			return true
		}
		for _, e := range s.Episodes {
			if e.Number == x.Number {
				return true
			}
		}
	}
	return false
}

type mdblist struct {
	base
	c   *remote.Client
	key string
	had had
}

// Lists reads the lists of the person whose key this is.
func (m *mdblist) Lists() adapter.ListSource { return lists.Open(m.c.Base, m.key) }

func (m *mdblist) at(path string) string { return path + "?apikey=" + url.QueryEscape(m.key) }

func (m *mdblist) Check(ctx context.Context) adapter.Health { return check(ctx, m) }

func (m *mdblist) Account(ctx context.Context) (string, error) {
	var u struct {
		Username string `json:"username"`
		Name     string `json:"name"`
	}
	status, err := m.c.JSON(ctx, "GET", m.at("/user"), nil, &u)
	if err := need(m.c, status, err); err != nil {
		return "", err
	}
	if u.Username == "" {
		u.Username = u.Name
	}
	return u.Username, nil
}

func (m *mdblist) Send(ctx context.Context, list []adapter.Seen) ([]error, error) {
	var r struct {
		Missing history `json:"not_found"`
	}
	some, err := m.fresh(ctx, list)
	if err != nil {
		return nil, err
	}
	if len(some) == 0 {
		return make([]error, len(list)), nil
	}
	status, err := m.c.JSON(ctx, "POST", m.at("/sync/watched"), bundle(some, false), &r)
	if err := need(m.c, status, err); err != nil {
		return nil, err
	}
	return r.Missing.answers(m.c.Name, list), nil
}

type scrob struct {
	base
	c    *remote.Client
	had  had
	read map[int]bool // the shows it has answered for, and 0 for movies
}

func (s *scrob) Check(ctx context.Context) adapter.Health { return check(ctx, s) }

func (s *scrob) Account(ctx context.Context) (string, error) {
	status, err := s.c.JSON(ctx, "GET", "/api/proxy/history?limit=1", nil, &struct{}{})
	return "", need(s.c, status, err)
}

func (s *scrob) Send(ctx context.Context, list []adapter.Seen) (out []error, _ error) {
	for _, x := range list {
		var at any // empty means that nobody knows, and leaving it out means now
		if x.At > 0 {
			at = day(x.At)
		} else if there, err := s.has(ctx, x); err != nil {
			return out, err
		} else if there {
			out = append(out, nil)
			continue
		}
		b := map[string]any{"media_type": "movie", "tmdb_id": x.TMDB, "watched_at": at, "source": "cachearr"}
		if x.Episode {
			b = map[string]any{"media_type": "episode", "series_tmdb_id": x.TMDB, "season_number": x.Season, "episode_number": x.Number, "watched_at": at, "source": "cachearr"}
		}
		var r struct {
			Detail any `json:"detail"`
		}
		status, err := s.c.JSON(ctx, "POST", "/api/proxy/history", b, &r)
		said, _ := r.Detail.(string)
		switch {
		case err == nil && status == http.StatusConflict: // it has this one already
			out = append(out, nil)
		case err == nil && status == http.StatusNotFound && strings.Contains(said, "error") && !strings.Contains(said, "404"):
			return out, &remote.Outage{Message: "Scrob couldn't look a title up on TMDB. Check the TMDB key in Scrob's settings."}
		case err == nil && status == http.StatusNotFound:
			out = append(out, missing(s.c.Name, x))
		default:
			if err := need(s.c, status, err); err != nil {
				return out, err
			}
			out = append(out, nil)
		}
	}
	return out, nil
}

const completed = 3 // Yamtrack's number for it

type yamtrack struct {
	base
	c *remote.Client
}

func (y *yamtrack) Check(ctx context.Context) adapter.Health { return check(ctx, y) }

func (y *yamtrack) Account(ctx context.Context) (string, error) {
	var u struct {
		Username string `json:"username"`
	}
	status, err := y.c.JSON(ctx, "GET", "/api/v1/me/", nil, &u)
	if status == http.StatusNotFound { // up to 0.27 it doesn't say whose key it is
		status, err = y.c.JSON(ctx, "GET", "/api/v1/media/?limit=1", nil, &struct{}{})
	}
	if status == http.StatusNotFound {
		return "", &remote.Outage{Message: "Yamtrack's API is turned off, or the address isn't Yamtrack's. Add API_ENABLED=True to its settings in Docker and start it again."}
	}
	return u.Username, need(y.c, status, err)
}

func (y *yamtrack) Send(ctx context.Context, list []adapter.Seen) (out []error, _ error) {
	for _, x := range list {
		answer, err := y.one(ctx, x)
		if err != nil {
			return out, err
		}
		out = append(out, answer)
	}
	return out, nil
}

// one returns what Yamtrack says about one title, and separately what went wrong.
func (y *yamtrack) one(ctx context.Context, x adapter.Seen) (answer, _ error) {
	type entry struct {
		Source  string  `json:"source"`
		ID      string  `json:"media_id"`
		Season  *int    `json:"season_number,omitempty"`
		Episode *int    `json:"episode_number,omitempty"`
		Status  int     `json:"status,omitempty"`
		End     *string `json:"end_date"` // empty if nobody knows
	}
	id := itoa(x.TMDB)
	path, history := "/api/v1/media/movie/", "/api/v1/media/movie/tmdb/"+id+"/history/"
	b := entry{Source: "tmdb", ID: id, Status: completed}
	if x.At > 0 {
		at := day(x.At)
		b.End = &at
	}
	if x.Episode {
		path, history = "/api/v1/media/episode/", "/api/v1/media/tv/tmdb/"+id+"/"+itoa(x.Season)+"/"+itoa(x.Number)+"/history/"
		b.Season, b.Episode, b.Status = &x.Season, &x.Number, 0
	}
	if x.Again || x.At == 0 { // it takes everything twice, so look first
		if there, err := y.has(ctx, history, x); there || err != nil {
			return nil, err
		}
	}
	status, err := y.c.JSON(ctx, "POST", path, b, nil)
	if err == nil && status == http.StatusConflict {
		status, err = y.c.JSON(ctx, "POST", history, struct {
			Status int     `json:"status"`
			End    *string `json:"end_date"`
		}{completed, b.End}, nil)
	}
	if err == nil && status == http.StatusNotFound {
		return missing(y.c.Name, x), nil
	}
	return nil, need(y.c, status, err)
}

// Trim tidies an address for comparing.
func Trim(address string) string {
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(address), "/"))
}
