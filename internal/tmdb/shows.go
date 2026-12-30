package tmdb

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"cachearr/internal/adapter"
)

type named struct {
	Name string `json:"name"`
}

type show struct {
	ID        int      `json:"id"`
	Title     string   `json:"name"`
	Original  string   `json:"original_name"`
	Language  string   `json:"original_language"`
	Countries []string `json:"origin_country"`
	Overview  string   `json:"overview"`
	Tagline   string   `json:"tagline"`
	First     string   `json:"first_air_date"`
	Runtimes  []int    `json:"episode_run_time"`
	Poster    string   `json:"poster_path"`
	Backdrop  string   `json:"backdrop_path"`
	Images    images   `json:"images"`
	Genres    []named  `json:"genres"`
	Networks  []named  `json:"networks"`
	Creators  []named  `json:"created_by"`
	Score     float64  `json:"vote_average"`
	Votes     int      `json:"vote_count"`
	Status    string   `json:"status"`
	Type      string   `json:"type"`
	Seasons   []struct {
		Number int `json:"season_number"`
	} `json:"seasons"`
	Credits struct {
		Cast []struct {
			Name  string `json:"name"`
			Photo string `json:"profile_path"`
			Roles []struct {
				Character string `json:"character"`
			} `json:"roles"`
		} `json:"cast"`
	} `json:"aggregate_credits"`
	Keywords struct {
		Results []named `json:"results"`
	} `json:"keywords"`
	Titles struct {
		Results []struct {
			Country string `json:"iso_3166_1"`
			Title   string `json:"title"`
		} `json:"results"`
	} `json:"alternative_titles"`
	IDs struct {
		IMDB string `json:"imdb_id"`
		TVDB int    `json:"tvdb_id"`
	} `json:"external_ids"`
	Ratings struct {
		Results []struct {
			Country string `json:"iso_3166_1"`
			Rating  string `json:"rating"`
		} `json:"results"`
	} `json:"content_ratings"`
}

func latin(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool { return r > 0x24F && r < 0x2000 || r > 0x206F })
}

func (s show) convert() adapter.Show {
	o := adapter.Show{TMDB: s.ID, TVDB: s.IDs.TVDB, IMDB: s.IDs.IMDB, Title: s.Title, Original: s.Original, Language: s.Language, Countries: s.Countries, Overview: s.Overview, Tagline: s.Tagline,
		Poster: strings.TrimPrefix(s.Poster, "/"), Backdrop: strings.TrimPrefix(s.Backdrop, "/"), Logo: s.Images.logo(), Score: s.Score, Votes: s.Votes, Stage: s.Status, Type: s.Type}
	if len(s.First) >= 10 {
		o.First = s.First[:10]
		o.Year, _ = strconv.Atoi(s.First[:4])
	}
	if len(s.Runtimes) > 0 {
		o.Runtime = s.Runtimes[0]
	}
	names := func(list []named) (out []string) {
		for _, x := range list {
			if x.Name != "" && !slices.Contains(out, x.Name) {
				out = append(out, x.Name)
			}
		}
		return out
	}
	o.Genres, o.Networks, o.Creators, o.Keywords = names(s.Genres), names(s.Networks), names(s.Creators), names(s.Keywords.Results)
	for _, t := range s.Titles.Results {
		o.Aliases = append(o.Aliases, t.Title)
		if t.Country == "JP" && s.Language == "ja" && o.Romaji == "" && latin(t.Title) && !strings.EqualFold(t.Title, s.Title) {
			o.Romaji = t.Title
		}
	}
	for _, r := range s.Ratings.Results {
		if r.Country == "US" {
			o.Rating = r.Rating
		}
	}
	for n, p := range s.Credits.Cast {
		if n == 15 {
			break
		}
		x := adapter.Person{Name: p.Name, Photo: strings.TrimPrefix(p.Photo, "/")}
		if len(p.Roles) > 0 {
			x.Role = p.Roles[0].Character
		}
		o.Cast = append(o.Cast, x)
	}
	return o
}

func (c *client) SearchShows(ctx context.Context, query string) ([]adapter.Show, error) {
	q := url.Values{"query": {query}, "include_adult": {"false"}}
	if w := strings.Fields(query); len(w) > 1 { // "Battlestar Galactica 2004" should find that one
		if y := strings.Trim(w[len(w)-1], "()"); len(y) == 4 && (strings.HasPrefix(y, "19") || strings.HasPrefix(y, "20")) {
			if _, err := strconv.Atoi(y); err == nil {
				out, err := c.shows(ctx, "/3/search/tv?"+url.Values{"query": {strings.Join(w[:len(w)-1], " ")}, "include_adult": {"false"}, "first_air_date_year": {y}}.Encode())
				if err != nil || len(out) > 0 {
					return out, err
				}
			}
		}
	}
	return c.shows(ctx, "/3/search/tv?"+q.Encode())
}

func (c *client) Namesake(ctx context.Context, id int) (*adapter.Namesake, error) {
	var s struct {
		show
		Last string `json:"last_air_date"`
	}
	status, err := c.api.JSON(ctx, "GET", fmt.Sprintf("/3/tv/%d", id), nil, &s)
	if status == http.StatusNotFound {
		return nil, nil
	}
	if err := c.api.Need(status, err); err != nil {
		return nil, err
	}
	x := s.convert()
	n := &adapter.Namesake{Year: x.Year, Votes: x.Votes, First: x.First, Ended: adapter.Over(x.Stage)}
	if len(s.Last) == 10 {
		n.Last = s.Last
	}
	for _, t := range s.Seasons {
		n.Seasons = max(n.Seasons, t.Number)
	}
	return n, nil
}

func (c *client) RecommendedShows(ctx context.Context, id int) ([]adapter.Show, error) {
	return c.shows(ctx, fmt.Sprintf("/3/tv/%d/recommendations", id))
}

func (c *client) FindShow(ctx context.Context, tvdb int) (int, error) {
	var r struct {
		Shows []struct {
			ID int `json:"id"`
		} `json:"tv_results"`
	}
	status, err := c.api.JSON(ctx, "GET", fmt.Sprintf("/3/find/%d?external_source=tvdb_id", tvdb), nil, &r)
	if status == http.StatusNotFound {
		return 0, nil
	}
	if err := c.api.Need(status, err); err != nil || len(r.Shows) != 1 {
		return 0, err
	}
	return r.Shows[0].ID, nil
}

func (c *client) shows(ctx context.Context, path string) ([]adapter.Show, error) {
	var r struct {
		Results []show `json:"results"`
	}
	status, err := c.api.JSON(ctx, "GET", path, nil, &r)
	if status == http.StatusNotFound {
		return nil, nil
	}
	if err := c.api.Need(status, err); err != nil {
		return nil, err
	}
	out := []adapter.Show{}
	for _, s := range r.Results {
		if s.ID > 0 && s.Title != "" {
			out = append(out, s.convert())
		}
	}
	return out, nil
}

func (c *client) Show(ctx context.Context, id int) (*adapter.Show, []adapter.Episode, error) {
	var s show
	status, err := c.api.JSON(ctx, "GET", fmt.Sprintf("/3/tv/%d?append_to_response=alternative_titles,external_ids,aggregate_credits,keywords,content_ratings,images&include_image_language=en,null", id), nil, &s)
	if status == http.StatusNotFound {
		return nil, nil, nil
	}
	if err := c.api.Need(status, err); err != nil {
		return nil, nil, err
	}
	var parts []string
	for _, x := range s.Seasons {
		parts = append(parts, fmt.Sprintf("season/%d", x.Number))
	}
	episodes := []adapter.Episode{}
	for chunk := range slices.Chunk(parts, 20) { // TMDB sends at most 20 parts at once
		var r map[string]json.RawMessage
		if err := c.api.Need(c.api.JSON(ctx, "GET", fmt.Sprintf("/3/tv/%d?append_to_response=%s", id, strings.Join(chunk, ",")), nil, &r)); err != nil {
			return nil, nil, err
		}
		for _, part := range chunk {
			var x struct {
				Episodes []struct {
					Season   int    `json:"season_number"`
					Number   int    `json:"episode_number"`
					Title    string `json:"name"`
					Overview string `json:"overview"`
					Aired    string `json:"air_date"`
					Runtime  int    `json:"runtime"`
				} `json:"episodes"`
			}
			if r[part] == nil || json.Unmarshal(r[part], &x) != nil {
				continue
			}
			for _, e := range x.Episodes {
				if len(e.Aired) != 10 {
					e.Aired = ""
				}
				if e.Number > 0 {
					episodes = append(episodes, adapter.Episode(e))
				}
			}
		}
	}
	o := s.convert()
	if o.Runtime == 0 {
		total, n := 0, 0
		for _, e := range episodes {
			if e.Runtime > 0 && e.Season > 0 {
				total, n = total+e.Runtime, n+1
			}
		}
		o.Runtime = total / max(n, 1)
	}
	return &o, episodes, nil
}

const orderLimit = 12 // no show needs more

// Orders are what TMDB calls episode groups: the order of a disc set, or of a streaming service.
func (c *client) Orders(ctx context.Context, id int) ([]adapter.Order, error) {
	var list struct {
		Results []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Type int    `json:"type"`
		} `json:"results"`
	}
	status, err := c.api.JSON(ctx, "GET", fmt.Sprintf("/3/tv/%d/episode_groups", id), nil, &list)
	if status == http.StatusNotFound {
		return nil, nil
	}
	if err := c.api.Need(status, err); err != nil {
		return nil, err
	}
	type entry struct {
		Season int    `json:"season_number"`
		Number int    `json:"episode_number"`
		Title  string `json:"name"`
		Aired  string `json:"air_date"`
		Order  int    `json:"order"`
	}
	var out []adapter.Order
	for _, g := range list.Results {
		if g.Type == 2 || g.Type == 5 || len(out) == orderLimit { // counted over all seasons, or by story
			continue
		}
		var x struct {
			Groups []struct {
				Name     string  `json:"name"`
				Order    int     `json:"order"`
				Episodes []entry `json:"episodes"`
			} `json:"groups"`
		}
		status, err := c.api.JSON(ctx, "GET", "/3/tv/episode_group/"+url.PathEscape(g.ID), nil, &x)
		if status == http.StatusNotFound {
			continue
		}
		if err := c.api.Need(status, err); err != nil {
			return nil, err
		}
		o := adapter.Order{Source: "TMDB", Name: g.Name}
		seen := map[int]bool{}
		for _, part := range x.Groups {
			n, ok := seasonNamed(part.Name)
			if !ok {
				n = part.Order
			}
			if n == 0 || seen[n] { // specials have no order that anyone follows
				continue
			}
			seen[n] = true
			slices.SortStableFunc(part.Episodes, func(a, b entry) int { return a.Order - b.Order })
			for i, e := range part.Episodes {
				o.Episodes = append(o.Episodes, adapter.Numbered{Season: n, Number: i + 1, Title: e.Title, Aired: e.Aired, TMDB: []int{e.Season, e.Number}})
			}
		}
		if len(o.Episodes) > 0 {
			out = append(out, o)
		}
	}
	return out, nil
}

// seasonNamed reads "Season 2", "Series 2 (2015)" and "Staffel 2".
func seasonNamed(name string) (int, bool) {
	for _, w := range strings.Fields(name) {
		if n, err := strconv.Atoi(strings.Trim(w, ".:,()-")); err == nil && n > 0 && n < 100 {
			return n, true
		}
	}
	return 0, strings.Contains(strings.ToLower(name), "special")
}

func (c *client) Episode(ctx context.Context, show, season, number int) (*adapter.EpisodeMore, error) {
	var e struct {
		Score float64 `json:"vote_average"`
		Votes int     `json:"vote_count"`
		Crew  []struct {
			Name string `json:"name"`
			Job  string `json:"job"`
		} `json:"crew"`
		Guests []struct {
			Name  string `json:"name"`
			Role  string `json:"character"`
			Photo string `json:"profile_path"`
		} `json:"guest_stars"`
		IDs struct {
			IMDB string `json:"imdb_id"`
		} `json:"external_ids"`
	}
	status, err := c.api.JSON(ctx, "GET", fmt.Sprintf("/3/tv/%d/season/%d/episode/%d?append_to_response=external_ids", show, season, number), nil, &e)
	if status == http.StatusNotFound {
		return nil, nil
	}
	if err := c.api.Need(status, err); err != nil {
		return nil, err
	}
	o := &adapter.EpisodeMore{IMDB: e.IDs.IMDB, Score: e.Score, Votes: e.Votes, Directors: []string{}, Writers: []string{}, Guests: []adapter.Person{}}
	for _, p := range e.Crew {
		switch p.Job {
		case "Director":
			if !slices.Contains(o.Directors, p.Name) {
				o.Directors = append(o.Directors, p.Name)
			}
		case "Writer", "Teleplay", "Screenplay", "Story":
			if !slices.Contains(o.Writers, p.Name) {
				o.Writers = append(o.Writers, p.Name)
			}
		}
	}
	for _, p := range e.Guests[:min(len(e.Guests), 20)] {
		o.Guests = append(o.Guests, adapter.Person{Name: p.Name, Role: p.Role, Photo: strings.TrimPrefix(p.Photo, "/")})
	}
	return o, nil
}
