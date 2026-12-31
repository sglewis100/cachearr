package adapter

import "context"

// Lists is what other people watch and like, kept by a site such as MDBList.
const Lists Kind = "lists"

// Listed is a title on a list. Poster is a file on TMDB, and can be empty, just like Genres.
type Listed struct {
	Kind   string   `json:"kind"` // movie or show
	TMDB   int      `json:"tmdbId"`
	Title  string   `json:"title"`
	Year   int      `json:"year"`
	Poster string   `json:"poster,omitempty"`
	Genres []string `json:"genres,omitempty"`
}

// Franchise is a collection of titles on MDBList, such as the Marvel movies and shows.
type Franchise struct {
	List     int // the list with its titles
	Universe bool
	Name     string
	Poster   string
}

// OwnList is a list that belongs to the person whose key is used, or that they liked.
type OwnList struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	By    string `json:"by,omitempty"` // whose it is, if it's someone else's
	Count int    `json:"count"`
}

type ListSource interface {
	Service
	// Official gives the titles of one of the site's own lists, for a kind.
	Official(ctx context.Context, slug, kind string) ([]Listed, error)
	// Streaming gives JustWatch's chart for a number of days, in a country and on one service or all.
	Streaming(ctx context.Context, kind string, days int, country, provider string) ([]Listed, error)
	// Franchises gives the ones that a title belongs to.
	Franchises(ctx context.Context, kind string, tmdb int) ([]Franchise, error)
	Items(ctx context.Context, list int) ([]Listed, error)
	Own(ctx context.Context) ([]OwnList, error)
}

// Collected is a film collection on TMDB.
type Collected struct {
	ID     int
	Name   string
	Poster string
	Parts  []Listed
}

// Card is the little that's needed to show a title among others.
type Card struct {
	Listed
	Released   string // the day, or empty
	Collection int    // the film collection it's part of on TMDB, or 0
}

// Showcase looks up titles and collections for pages with many of them. A nil answer means that it's gone.
type Showcase interface {
	Card(ctx context.Context, kind string, tmdb int) (*Card, error)
	Collected(ctx context.Context, id int) (*Collected, error)
	SearchCollections(ctx context.Context, query string) ([]Collected, error)
}
