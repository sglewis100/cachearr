package library

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"cachearr/internal/events"
	"cachearr/internal/release"
)

const maxHistory = 5000

// part names episodes for the history, so each one can have its own. Number 0 is a whole season.
func part(refs ...release.Ref) string {
	var b strings.Builder
	for _, r := range refs {
		fmt.Fprintf(&b, " %dx%d", r.Season, r.Number)
	}
	return b.String() + " "
}

// ShowHistory returns what happened to a show, newest first, or to one episode if number isn't 0.
func (s *Service) ShowHistory(ctx context.Context, id string, season, number int) ([]events.Event, error) {
	if _, err := s.show(ctx, id); err != nil {
		return nil, err
	}
	all, err := events.For(ctx, s.db, id, maxHistory)
	if err != nil || number == 0 {
		return all, err
	}
	type link struct {
		title string
		at    int64
	}
	var links []link
	rows, err := s.db.QueryContext(ctx, "SELECT title,linked_at FROM episode_copies WHERE show_id=? AND season=? AND number=?", id, season, number)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l link
		if err := rows.Scan(&l.title, &l.at); err != nil {
			return nil, err
		}
		links = append(links, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	one, whole := part(release.Ref{Season: season, Number: number}), part(release.Ref{Season: season})
	out := []events.Event{}
	for _, e := range all {
		about := strings.Contains(e.Part, one) || strings.Contains(e.Part, whole)
		if e.Part == "" { // recorded before episodes were noted, so go by what it says
			switch e.Action {
			case "show.linked":
				for _, l := range links {
					about = about || max(e.At-l.at, l.at-e.At) <= 120 && strings.Contains(e.Detail, ": "+l.title+" on ")
				}
			case "show.wanted", "show.unwanted":
				about = e.Detail == wantLabel(season, 0) || e.Detail == wantLabel(season, number)
			case "show.trimmed":
				about = inLabel(e.Detail, season, number)
			}
		}
		if about {
			out = append(out, e)
		}
	}
	return out, nil
}

func wantLabel(season, number int) string {
	switch {
	case number > 0:
		return fmt.Sprintf("season %d, episode %d", season, number)
	case season == 0:
		return "the specials"
	}
	return fmt.Sprintf("season %d", season)
}

var labelled = regexp.MustCompile(`^Season (\d+), episodes? (\d+)(?: to (\d+))?$`)

func inLabel(label string, season, number int) bool {
	m := labelled.FindStringSubmatch(label)
	if m == nil {
		return false
	}
	in, _ := strconv.Atoi(m[1])
	from, _ := strconv.Atoi(m[2])
	to := from
	if m[3] != "" {
		to, _ = strconv.Atoi(m[3])
	}
	return in == season && from <= number && number <= to
}
