package library

import (
	"cmp"
	"context"
	"slices"
	"time"

	"cachearr/internal/integrations"
)

// Date is something that comes out on a day in the calendar.
type Date struct {
	Day     string `json:"day"`
	Kind    string `json:"kind"` // movie, episode or sport
	ID      string `json:"id"`   // of the movie, show or sports event
	Title   string `json:"title"`
	Release string `json:"release,omitempty"` // cinema, digital or physical, for a movie
	Season  int    `json:"season"`
	Number  int    `json:"number"`
	Name    string `json:"name,omitempty"`  // of the episode
	AirAt   int64  `json:"airAt,omitempty"` // when it has finished airing
	Status  string `json:"status"`          // ready, missing or waiting
}

const longest = 62 // days in one answer

// Calendar lists what comes out from one day up to and including another: the release dates of every
// movie, and the episodes that are wanted or already here.
func (s *Service) Calendar(ctx context.Context, from, to string) ([]Date, error) {
	a, err1 := time.Parse(day, from)
	b, err2 := time.Parse(day, to)
	switch {
	case err1 != nil:
		return nil, integrations.FieldErrors{"from": "Enter a date."}
	case err2 != nil || b.Before(a) || b.Sub(a) > longest*24*time.Hour:
		return nil, integrations.FieldErrors{"to": "Choose a date up to two months later."}
	}
	out := []Date{}
	movies, err := s.db.QueryContext(ctx, `SELECT m.id,m.title,m.status,d.key,d.value FROM movies m, json_each(m.data) d
		WHERE (m.wanted=1 OR m.link<>'') AND d.key IN ('cinema','digital','physical') AND d.value BETWEEN ? AND ?`, from, to)
	if err != nil {
		return nil, err
	}
	defer movies.Close()
	for movies.Next() {
		d := Date{Kind: "movie"}
		var status string
		if err := movies.Scan(&d.ID, &d.Title, &status, &d.Release, &d.Day); err != nil {
			return nil, err
		}
		switch status {
		case "available":
			d.Status = "ready"
		case "waiting":
			d.Status = "waiting"
		default:
			d.Status = "missing"
		}
		out = append(out, d)
	}
	if err := movies.Err(); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT e.aired,s.id,s.title,e.season,e.number,e.title,e.air_at,
		CASE WHEN e.link<>'' THEN 'ready' WHEN e.air_at=0 OR e.air_at>? THEN 'waiting' ELSE 'missing' END
		FROM episodes e JOIN shows s ON s.id=e.show_id WHERE e.aired BETWEEN ? AND ? AND (e.link<>'' OR e.wanted=1 AND e.aside=0)`, s.Now().Unix(), from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		d := Date{Kind: "episode"}
		if err := rows.Scan(&d.Day, &d.ID, &d.Title, &d.Season, &d.Number, &d.Name, &d.AirAt, &d.Status); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if s.SportsOn(ctx) {
		// By the day it starts here, as an evening in America is the next day elsewhere.
		list, err := s.sportEvents(ctx, "e.day BETWEEN date(?,'-1 day') AND date(?,'+1 day') AND e.status<>'skipped'", from, to)
		if err != nil {
			return nil, err
		}
		for _, e := range list {
			d := Date{Kind: "sport", ID: e.ID, Title: e.Name, Name: e.League, Day: e.Day, AirAt: e.Starts, Status: "missing"}
			if e.Starts > 0 {
				d.Day = time.Unix(e.Starts, 0).In(s.Now().Location()).Format(day)
			}
			if d.Day < from || d.Day > to {
				continue
			}
			switch e.Status {
			case "available":
				d.Status = "ready"
			case "waiting":
				d.Status = "waiting"
			case "stopped":
				d.Status = "stopped"
			}
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b Date) int {
		return cmp.Or(cmp.Compare(a.Day, b.Day), cmp.Compare(a.Title, b.Title), cmp.Compare(a.ID, b.ID), cmp.Compare(a.Season, b.Season), cmp.Compare(a.Number, b.Number), cmp.Compare(a.Release, b.Release))
	})
	return out, rows.Err()
}
