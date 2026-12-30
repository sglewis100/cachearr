package trackers

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"cachearr/internal/adapter"
)

// Something watched at a time nobody knows has no date. Every tracker needs that said in its own way, and
// would count it twice, so it's sent only when the tracker doesn't have it at all.

// unknown is Simkl's own way to say it (api.simkl.org/conventions/dates). MDBList has none, and would take a
// missing date for today. It shows the day where the person lives, so noon keeps it on January 1.
const (
	unknown = "1970-01-01T00:00:01Z"
	noon    = "1970-01-01T12:00:00Z"
)

func dated(at int64, simkl bool) string {
	switch {
	case at > 0:
		return day(at)
	case simkl:
		return unknown
	}
	return noon
}

// had is what a tracker already has. It's asked for once, and only if something without a date is sent.
type had map[adapter.Seen]bool

func plain(x adapter.Seen) adapter.Seen {
	return adapter.Seen{Episode: x.Episode, TMDB: x.TMDB, Season: x.Season, Number: x.Number}
}

// fill reads everything watched on MDBList, with a thousand titles in each answer.
func (m *mdblist) fill(ctx context.Context) error {
	all := had{}
	for _, kind := range []string{"movie", "episode"} {
		for cursor := ""; ; {
			var r struct {
				Movies []struct {
					TMDB int `json:"tmdb"`
				} `json:"movies"`
				Episodes []struct {
					Show   int `json:"show"`
					Season int `json:"season"`
					Number int `json:"episode"`
				} `json:"episodes"`
				Page struct {
					Next string `json:"next_cursor"`
				} `json:"pagination"`
			}
			q := url.Values{"mediatype": {kind}, "extended": {"ids_only"}, "limit": {"1000"}, "cursor": {cursor}}
			status, err := m.c.JSON(ctx, "GET", m.at("/sync/watched")+"&"+q.Encode(), nil, &r)
			if err := need(m.c, status, err); err != nil {
				return err
			}
			for _, x := range r.Movies {
				all[adapter.Seen{TMDB: x.TMDB}] = true
			}
			for _, x := range r.Episodes {
				all[adapter.Seen{Episode: true, TMDB: x.Show, Season: x.Season, Number: x.Number}] = true
			}
			if r.Page.Next == "" || r.Page.Next == cursor {
				break
			}
			cursor = r.Page.Next
		}
	}
	m.had = all
	return nil
}

// fresh leaves out what's undated and on MDBList already.
func (m *mdblist) fresh(ctx context.Context, list []adapter.Seen) ([]adapter.Seen, error) {
	var out []adapter.Seen
	for _, x := range list {
		if x.At == 0 {
			if m.had == nil {
				if err := m.fill(ctx); err != nil {
					return nil, err
				}
			}
			if m.had[plain(x)] {
				continue
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// has says whether Scrob has this one, whenever it was. It answers for a whole show, or all movies, at once.
func (s *scrob) has(ctx context.Context, x adapter.Seen) (bool, error) {
	show := 0
	if x.Episode {
		show = x.TMDB
	}
	if !s.read[show] {
		if s.had == nil {
			s.had, s.read = had{}, map[int]bool{}
		}
		for page := 1; ; page++ {
			var r struct {
				Pages int `json:"total_pages"`
				Scope *struct {
					Show int `json:"show_tmdb_id"`
				} `json:"scope"`
				Results []struct {
					Media struct {
						TMDB   int `json:"tmdb_id"`
						Season int `json:"season_number"`
						Number int `json:"episode_number"`
					} `json:"media"`
				} `json:"results"`
			}
			q := url.Values{"type": {"movie"}, "page_size": {"100"}, "page": {strconv.Itoa(page)}}
			if show > 0 {
				q.Set("type", "episode")
				q.Set("show_tmdb_id", itoa(show))
			}
			status, err := s.c.JSON(ctx, "GET", "/api/proxy/history?"+q.Encode(), nil, &r)
			if err := need(s.c, status, err); err != nil {
				return false, err
			}
			if show > 0 && (r.Scope == nil || r.Scope.Show != show) { // an older one, which can't answer for one show
				break
			}
			for _, h := range r.Results {
				if show > 0 {
					s.had[adapter.Seen{Episode: true, TMDB: show, Season: h.Media.Season, Number: h.Media.Number}] = true
				} else {
					s.had[adapter.Seen{TMDB: h.Media.TMDB}] = true
				}
			}
			if page >= r.Pages {
				break
			}
		}
		s.read[show] = true
	}
	return s.had[plain(x)], nil
}

// has says whether Yamtrack has this one: at the same moment, or at any if that isn't known.
func (y *yamtrack) has(ctx context.Context, history string, x adapter.Seen) (bool, error) {
	var r struct {
		List []struct {
			End    string `json:"end_date"`
			Status int    `json:"status"`
		} `json:"results"`
	}
	status, err := y.c.JSON(ctx, "GET", history+"?limit=100", nil, &r)
	if err == nil && status == http.StatusNotFound {
		return false, nil
	}
	if err := need(y.c, status, err); err != nil {
		return false, err
	}
	for _, h := range r.List {
		if x.At == 0 && h.Status == completed || x.At > 0 && same(h.End, x.At) {
			return true, nil
		}
	}
	return false, nil
}
