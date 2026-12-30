package library

import (
	"cachearr/internal/events"
	"cachearr/internal/release"
)

// People who can't manage the library see what there is to watch, but not which releases and services
// it comes from, what was found or tried, or who did what. These leave that out of what they're sent.

func (m *Movie) plain() { m.Note, m.Misses = "", 0 }

// plain keeps whether a file works.
func (c *Copy) plain() *Copy {
	if c == nil {
		return nil
	}
	return &Copy{LinkedAt: c.LinkedAt, Health: c.Health, Points: []release.Point{}}
}

func (c *Coming) plain() *Coming {
	if c == nil {
		return nil
	}
	return &Coming{Since: c.Since, Until: c.Until}
}

// Plain is the movie for someone who can't manage the library.
func (d *Details) Plain() *Details {
	d.Movie.plain()
	return &Details{Movie: d.Movie, Coming: d.Coming.plain(), Copy: d.Copy.plain(), Backups: []*Backup{}, Results: []Result{}, History: []events.Event{}}
}

// Plain is the show for someone who can't manage the library.
func (d *ShowDetails) Plain() *ShowDetails {
	out := &ShowDetails{Show: d.Show, Searching: d.Searching, Seasons: []*Season{}, Words: d.Words, Suspects: []Suspect{}}
	for _, s := range d.Seasons {
		x := &Season{Number: s.Number, Working: s.Working, Searched: s.Searched, Episodes: s.Episodes}
		for _, e := range s.Episodes {
			e.Note, e.Copy, e.Backups, e.Better, e.Coming = "", e.Copy.plain(), nil, false, e.Coming.plain()
		}
		out.Seasons = append(out.Seasons, x)
	}
	return out
}

// PlainMovies is the overview for someone who can't manage the library.
func PlainMovies(list []Listed) []Listed {
	for n := range list {
		x := &list[n]
		x.Movie.plain()
		x.Added = ""
		if f := x.File; f != nil {
			x.File = &File{Resolution: f.Resolution, HDR: f.HDR, Broken: f.Broken}
		}
	}
	return list
}

// PlainShows is the overview for someone who can't manage the library.
func PlainShows(list []*ListedShow) []*ListedShow {
	for _, x := range list {
		x.Added, x.Better = "", 0
		seen, files := map[int]*Alike{}, []*Alike{}
		for _, f := range x.Files {
			if a := seen[f.Resolution]; a != nil {
				a.Count += f.Count
				continue
			}
			seen[f.Resolution] = &Alike{Resolution: f.Resolution, Count: f.Count}
			files = append(files, seen[f.Resolution])
		}
		x.Files = files
	}
	return list
}

// PlainWanted leaves out why there's no file yet, which can name releases and services.
func PlainWanted(list []Wanted) []Wanted {
	for n := range list {
		list[n].Note = ""
	}
	return list
}
