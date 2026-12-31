package library

import (
	"cachearr/internal/timing"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"time"

	"cachearr/internal/adapter"
)

var imdbNumber = regexp.MustCompile(`^tt\d{5,10}$`)

const (
	scoresPause = 15 * time.Minute // after a failure, so a page isn't slow each time
)

// Scores are what other sites think of a title, or nil if there's no service for that, or nothing known.
// They're looked up when someone opens its page, and never matter for anything else.
func (s *Service) Scores(ctx context.Context, imdb string) (*adapter.Scores, error) {
	if !imdbNumber.MatchString(imdb) {
		return nil, nil
	}
	list, err := s.conn.Ready(ctx, adapter.Ratings)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	kept, at := &adapter.Scores{}, int64(0)
	err = s.db.QueryRowContext(ctx, "SELECT score,votes,critics,got_at FROM scores WHERE imdb=?", imdb).Scan(&kept.IMDB, &kept.Votes, &kept.Critics, &at)
	if errors.Is(err, sql.ErrNoRows) {
		kept = nil
	} else if err != nil {
		return nil, err
	}
	now := s.Now()
	s.mu.Lock()
	quiet := now.Before(s.scoresAt)
	s.mu.Unlock()
	if kept != nil && now.Unix()-at < int64(s.Timing.For(timing.Scores).Seconds()) || quiet {
		return kept.OrNil(), nil
	}
	for _, r := range list {
		x, ok := r.Service.(adapter.Rater)
		if !ok {
			continue
		}
		inner, stop := context.WithTimeout(ctx, 8*time.Second)
		got, err := x.Scores(inner, imdb)
		stop()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			s.log.Warn("could not get scores", "service", r.Name, "error", err)
			s.mu.Lock()
			s.scoresAt = now.Add(scoresPause)
			s.mu.Unlock()
			return kept.OrNil(), nil
		}
		if got == nil {
			got = &adapter.Scores{}
		}
		if _, err := s.db.ExecContext(ctx, "INSERT INTO scores(imdb,score,votes,critics,got_at) VALUES(?,?,?,?,?) ON CONFLICT DO UPDATE SET score=excluded.score,votes=excluded.votes,critics=excluded.critics,got_at=excluded.got_at", imdb, got.IMDB, got.Votes, got.Critics, now.Unix()); err != nil {
			return nil, err
		}
		return got.OrNil(), nil
	}
	return kept.OrNil(), nil
}

// ScoresOf does that for something in the library.
func (s *Service) ScoresOf(ctx context.Context, kind, id string) (*adapter.Scores, error) {
	if kind == "shows" {
		x, err := s.show(ctx, id)
		if err != nil {
			return nil, err
		}
		return s.Scores(ctx, x.Info.IMDB)
	}
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.Scores(ctx, m.Info.IMDB)
}

// EpisodeDetails is an episode's description, people and scores.
type EpisodeDetails struct {
	Season   int                  `json:"season"`
	Number   int                  `json:"number"`
	Title    string               `json:"title"`
	Overview string               `json:"overview"`
	Aired    string               `json:"aired"`
	Runtime  int                  `json:"runtime"`
	More     *adapter.EpisodeMore `json:"more"`
	Scores   *adapter.Scores      `json:"scores"`
}

// Episode looks up the rest about an episode when someone asks for it. None of it is kept, except scores.
func (s *Service) Episode(ctx context.Context, id string, season, number int) (*EpisodeDetails, error) {
	x, err := s.show(ctx, id)
	if err != nil {
		return nil, err
	}
	d := &EpisodeDetails{Season: season, Number: number}
	var there string
	err = s.db.QueryRowContext(ctx, "SELECT title,overview,aired,runtime,tmdb FROM episodes WHERE show_id=? AND season=? AND number=?", id, season, number).Scan(&d.Title, &d.Overview, &d.Aired, &d.Runtime, &there)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &Stop{"That show has no such episode."}
	}
	if err != nil {
		return nil, err
	}
	if x.Order != adapter.ByTMDB {
		if n, _ := fmt.Sscanf(there, "%d.%d", &season, &number); n != 2 { // TMDB doesn't have it
			return d, nil
		}
	}
	meta, err := s.metadata(ctx)
	if err != nil {
		return nil, err
	}
	if d.More, err = meta.Episode(ctx, x.Info.TMDB, season, number); err != nil || d.More == nil {
		return d, err
	}
	d.Scores, err = s.Scores(ctx, d.More.IMDB)
	return d, err
}
