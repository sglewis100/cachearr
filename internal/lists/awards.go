package lists

import (
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"encoding/json"
	"slices"
	"sync"

	"cachearr/internal/adapter"
	"cachearr/internal/auth"
	"cachearr/internal/library"
)

// awards.json.gz has who was nominated and who won: facts and TMDB numbers only. It's made and checked by
// tools/awards, and comes with Cachearr, so nobody's server has to ask for it.
//
//go:embed awards.json.gz
var packed []byte

type entry struct {
	Title int    `json:"t"` // its place among the titles
	Who   string `json:"p,omitempty"`
	Won   bool   `json:"w,omitempty"`
}

type category struct {
	Name    string  `json:"name"`
	Entries []entry `json:"entries"`
}

type award struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Years []struct {
		Year       int        `json:"year"`
		Categories []category `json:"categories"`
	} `json:"years"` // the newest first
}

type records struct {
	Titles []adapter.Listed `json:"titles"`
	Awards []award          `json:"awards"`
}

var open = sync.OnceValues(func() (*records, error) {
	z, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, err
	}
	r := &records{}
	return r, json.NewDecoder(z).Decode(r)
})

// Award is one with the years there's something for.
type Award struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Years []int  `json:"years"`
}

func Awards() ([]Award, error) {
	r, err := open()
	if err != nil {
		return nil, err
	}
	out := []Award{}
	for _, a := range r.Awards {
		x := Award{a.ID, a.Name, []int{}}
		for _, y := range a.Years {
			x.Years = append(x.Years, y.Year)
		}
		out = append(out, x)
	}
	return out, nil
}

type Category struct {
	Name  string   `json:"name"`
	Items []*Title `json:"items"` // the winners first
}

type Year struct {
	Categories []Category `json:"categories"`
	Rights
}

// Year gives the winners and nominees of an award in one year.
func (s *Service) Year(ctx context.Context, u *auth.User, id string, year int) (*Year, error) {
	r, err := open()
	if err != nil {
		return nil, err
	}
	out := &Year{Categories: []Category{}}
	var every []*Title
	for _, a := range r.Awards {
		for _, y := range a.Years {
			if a.ID != id || y.Year != year {
				continue
			}
			for _, c := range y.Categories {
				x := Category{Name: c.Name, Items: []*Title{}}
				for _, e := range c.Entries {
					x.Items = append(x.Items, &Title{Listed: r.Titles[e.Title], Who: e.Who, Won: e.Won})
				}
				slices.SortStableFunc(x.Items, func(a, b *Title) int {
					switch {
					case a.Won == b.Won:
						return 0
					case a.Won:
						return -1
					}
					return 1
				})
				every = append(every, x.Items...)
				out.Categories = append(out.Categories, x)
			}
		}
	}
	if len(out.Categories) == 0 {
		return nil, library.ErrNotFound
	}
	if err := s.dress(ctx, every); err != nil {
		return nil, err
	}
	if err := s.mark(ctx, u, every); err != nil {
		return nil, err
	}
	out.Rights, err = s.rights(ctx, u)
	return out, err
}
