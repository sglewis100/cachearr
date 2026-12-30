package silo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

// Silo notes every play of every profile, with how long was really watched. A mark set by hand is only in the
// catalog as that profile sees it.

func (s *client) Viewers(ctx context.Context) ([]adapter.Viewer, error) {
	out := []adapter.Viewer{}
	for cursor := ""; ; {
		var r struct {
			Items []struct {
				ID   string `json:"id"`
				Name string `json:"username"`
			} `json:"items"`
			Page page `json:"page"`
		}
		path := "/api/v2/admin/users?limit=100"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		if err := s.c.Need(s.c.JSON(ctx, "GET", path, nil, &r)); err != nil {
			return nil, err
		}
		for _, u := range r.Items {
			var p struct {
				Items []profile `json:"items"`
			}
			if err := s.c.Need(s.c.JSON(ctx, "GET", "/api/v2/admin/users/"+url.PathEscape(u.ID)+"/profiles", nil, &p)); err != nil {
				return nil, err
			}
			for _, x := range p.Items {
				out = append(out, adapter.Viewer{ID: u.ID + "/" + x.ID, Name: x.Name, Detail: u.Name})
			}
		}
		if !r.Page.More || r.Page.Next == "" || r.Page.Next == cursor {
			return out, nil
		}
		cursor = r.Page.Next
	}
}

type card struct {
	ID       string  `json:"content_id"`
	Type     string  `json:"type"`
	Title    string  `json:"title"`
	Year     int     `json:"year"`
	TMDB     string  `json:"tmdb_id"`
	TVDB     string  `json:"tvdb_id"`
	IMDB     string  `json:"imdb_id"`
	Series   string  `json:"series_title"`
	SeriesID string  `json:"series_id"`
	Season   int     `json:"season_number"`
	Number   int     `json:"episode_number"`
	Runtime  int     `json:"runtime"` // minutes
	Length   float64 `json:"duration_seconds"`
}

type play struct {
	ID       string   `json:"session_id"`
	Item     string   `json:"media_item_id"`
	Type     string   `json:"media_type"`
	Title    string   `json:"media_title"`
	Series   string   `json:"series_title"`
	Season   int      `json:"season_number"`
	Number   int      `json:"episode_number"`
	Began    string   `json:"started_at"`
	Ended    string   `json:"ended_at"`
	Start    *float64 `json:"start_position_seconds"`
	End      float64  `json:"end_position_seconds"`
	Length   float64  `json:"duration_seconds"`
	Played   *float64 `json:"played_seconds"`
	Done     bool     `json:"completed"`
	Client   string   `json:"client_name"`
	Platform string   `json:"device_platform"`
}

func (c card) seconds() int64 {
	if c.Length > 0 {
		return int64(c.Length)
	}
	return int64(c.Runtime) * 60
}

// ask reads something. Silo limits how much a key may ask for in a minute, so it waits when it's told to.
func (s *client) ask(ctx context.Context, path string, out any) (int, error) {
	for try := 0; ; try++ {
		res, b, err := s.c.Raw(ctx, "GET", path, nil, 32<<20)
		if err != nil {
			return 0, err
		}
		if res.StatusCode == http.StatusTooManyRequests && try < 3 {
			wait, _ := strconv.Atoi(res.Header.Get("Retry-After"))
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-time.After(time.Duration(min(max(wait, 1), 60)) * time.Second):
				continue
			}
		}
		if json.Unmarshal(b, out) != nil {
			return res.StatusCode, remote.ErrNotJSON
		}
		return res.StatusCode, nil
	}
}

// look finds out about many items with few questions. One that's gone is left empty.
func (s *client) look(ctx context.Context, cards map[string]card, ids []string) error {
	var need []string
	for _, id := range ids {
		if _, ok := cards[id]; !ok && id != "" {
			cards[id] = card{}
			need = append(need, id)
		}
	}
	for some := range slices.Chunk(need, 50) {
		var r struct {
			Items []card `json:"items"`
		}
		q := url.Values{"content_ids": some, "limit": {strconv.Itoa(len(some))}}
		if err := s.c.Need(s.ask(ctx, "/api/v2/admin/catalog/items?"+q.Encode(), &r)); err != nil {
			return err
		}
		for _, c := range r.Items {
			cards[c.ID] = c
		}
	}
	return nil
}

func (s *client) Viewings(ctx context.Context, viewer, next string, known int) (*adapter.Viewings, error) {
	user, who, _ := strings.Cut(viewer, "/")
	at := "/api/v2/admin/users/" + url.PathEscape(user) + "/profiles/" + url.PathEscape(who) + "/catalog"
	cards := map[string]card{}
	what := func(c card) (w adapter.Watched, _ bool) {
		ids := c
		w = adapter.Watched{Title: c.Title, Year: c.Year, Length: c.seconds()}
		switch c.Type {
		case "movie":
		case "episode":
			ids = cards[c.SeriesID]
			w = adapter.Watched{Episode: true, Title: c.Series, Year: ids.Year, Season: c.Season, Number: c.Number, Name: c.Title, Length: w.Length}
			if w.Title == "" {
				w.Title = ids.Title
			}
		default:
			return w, false
		}
		w.TMDB, _ = strconv.Atoi(ids.TMDB)
		w.TVDB, _ = strconv.Atoi(ids.TVDB)
		w.IMDB = ids.IMDB
		return w, true
	}

	out := &adapter.Viewings{Next: next}
	rule, _ := json.Marshal([]any{map[string]any{"match": "all", "rules": []any{map[string]any{"field": "watched", "op": "is", "value": true}}}})
	list := func(kind string, limit int, cursor string) (items []card, total int, p page, _ error) {
		var r struct {
			Items []card `json:"items"`
			Total int    `json:"total"`
			Page  page   `json:"page"`
		}
		q := url.Values{"type": {kind}, "limit": {strconv.Itoa(limit)}, "groups": {string(rule)}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		err := s.c.Need(s.ask(ctx, at+"?"+q.Encode(), &r))
		return r.Items, r.Total, r.Page, err
	}
	total := 0
	for _, kind := range []string{"movie", "episode"} {
		_, n, _, err := list(kind, 1, "")
		if err != nil {
			return nil, err
		}
		total += n
	}
	var marks []card
	if out.All = next == "" || total != known; out.All {
		for _, kind := range []string{"movie", "episode"} {
			for cursor := ""; ; {
				items, _, p, err := list(kind, 200, cursor)
				if err != nil {
					return nil, err
				}
				marks = append(marks, items...)
				if !p.More || p.Next == "" || p.Next == cursor {
					break
				}
				cursor = p.Next
			}
		}
	}

	var plays []play
	for cursor := ""; ; {
		var r struct {
			Items []play `json:"items"`
			Page  page   `json:"page"`
		}
		q := url.Values{"user_id": {user}, "profile_id": {who}, "limit": {"200"}}
		if from, _ := strconv.ParseInt(next, 10, 64); from > 0 {
			q.Set("ended_after", time.Unix(from, 0).Add(-48*time.Hour).UTC().Format(time.RFC3339))
		}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		if err := s.c.Need(s.ask(ctx, "/api/v2/admin/playback-history?"+q.Encode(), &r)); err != nil {
			return nil, err
		}
		plays = append(plays, r.Items...)
		if !r.Page.More || r.Page.Next == "" || r.Page.Next == cursor {
			break
		}
		cursor = r.Page.Next
	}

	// First the episodes and movies themselves, then the shows they belong to.
	var ids, shows []string
	for _, x := range plays {
		ids = append(ids, x.Item)
	}
	if err := s.look(ctx, cards, ids); err != nil {
		return nil, err
	}
	for _, c := range marks {
		shows = append(shows, c.SeriesID)
	}
	for _, id := range ids {
		shows = append(shows, cards[id].SeriesID)
	}
	if err := s.look(ctx, cards, shows); err != nil {
		return nil, err
	}

	for _, c := range marks {
		if w, ok := what(c); ok {
			out.Marks = append(out.Marks, adapter.Mark{Item: c.ID, What: w, Watched: true, Count: 1})
		}
	}
	last := int64(0)
	for _, x := range plays {
		began, _ := time.Parse(time.RFC3339Nano, x.Began)
		ended, err := time.Parse(time.RFC3339Nano, x.Ended)
		if err != nil || x.Type != "movie" && x.Type != "episode" {
			continue
		}
		last = max(last, ended.Unix())
		c := cards[x.Item]
		if c.Type == "" { // it's gone, but the play still says what it was
			c = card{Title: x.Title}
		}
		c.Type, c.Length = x.Type, max(x.Length, c.Length)
		if x.Type == "episode" {
			c.Season, c.Number, c.Series = x.Season, x.Number, x.Series
		}
		w, _ := what(c)
		p := adapter.Play{Key: x.ID, Item: x.Item, What: w, From: began.Unix(), At: ended.Unix(), Position: int64(x.End), Seconds: -1, Finished: x.Done, Device: x.Client}
		if p.Device == "" {
			p.Device = x.Platform
		}
		if x.Start != nil {
			p.Start = int64(*x.Start)
		}
		if x.Played != nil {
			p.Seconds = int64(*x.Played)
		}
		out.Plays = append(out.Plays, p)
	}
	slices.SortStableFunc(out.Plays, func(a, b adapter.Play) int { return int(a.At - b.At) })
	if last > 0 {
		out.Next = strconv.FormatInt(last, 10)
	} else if next == "" {
		out.Next = strconv.FormatInt(time.Now().Unix(), 10)
	}
	return out, nil
}
