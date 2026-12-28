package library

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"

	"cachearr/internal/adapter"
	"cachearr/internal/release"
)

// The library as Bazarr needs it: only what has a file, and with whole numbers for IDs.

// Video is a linked file.
type Video struct {
	ID       int64  // changes when another release takes over
	Path     string // of the link
	Release  string // the name that says most about this very file
	Size     int64
	LinkedAt int64
}

type NumberedMovie struct {
	ID      int64
	Info    adapter.Movie
	Folder  string
	Created int64
	Video   Video
}

type NumberedShow struct {
	ID       int64
	Info     adapter.Show
	Kind     string
	Folder   string
	Created  int64
	Episodes int // with a file
}

type NumberedEpisode struct {
	ID, Show       int64
	Season, Number int
	Title, Aired   string
	Video          Video
}

// number gives everything that has a file a number, if it doesn't have one yet.
func (s *Service) number(ctx context.Context) error {
	for _, q := range []string{
		"SELECT id,-1,-1 FROM movies m WHERE link<>'' AND NOT EXISTS(SELECT 1 FROM numbers WHERE title_id=m.id AND season=-1 AND number=-1)",
		"SELECT DISTINCT show_id,-1,-1 FROM episodes e WHERE link<>'' AND NOT EXISTS(SELECT 1 FROM numbers WHERE title_id=e.show_id AND season=-1 AND number=-1)",
		"SELECT show_id,season,number FROM episodes e WHERE link<>'' AND NOT EXISTS(SELECT 1 FROM numbers WHERE title_id=e.show_id AND season=e.season AND number=e.number)",
	} {
		var needed bool
		if err := s.db.QueryRowContext(ctx, "SELECT EXISTS("+q+")").Scan(&needed); err != nil {
			return err
		}
		if needed {
			if _, err := s.db.ExecContext(ctx, "INSERT OR IGNORE INTO numbers(title_id,season,number) "+q); err != nil {
				return err
			}
		}
	}
	return nil
}

// NumberedMovies lists the movies that have a file, or just the one with that number.
func (s *Service) NumberedMovies(ctx context.Context, only int64) ([]NumberedMovie, error) {
	if err := s.number(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT n.id,m.data,m.folder,m.created_at,c.id,m.link,c.title,c.size,c.linked_at FROM movies m
		JOIN numbers n ON n.title_id=m.id AND n.season=-1 AND n.number=-1 JOIN copies c ON c.movie_id=m.id AND c.current=1
		WHERE m.link<>'' AND (?1=0 OR n.id=?1) ORDER BY n.id`, only)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NumberedMovie{}
	for rows.Next() {
		var m NumberedMovie
		var data string
		v := &m.Video
		if err := rows.Scan(&m.ID, &data, &m.Folder, &m.Created, &v.ID, &v.Path, &v.Release, &v.Size, &v.LinkedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &m.Info); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// NumberedShows lists the shows that have a file, or just the one with that number.
func (s *Service) NumberedShows(ctx context.Context, only int64) ([]NumberedShow, error) {
	if err := s.number(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT n.id,s.data,s.kind,s.folder,s.created_at,(SELECT COUNT(*) FROM episodes WHERE show_id=s.id AND link<>'') AS here
		FROM shows s JOIN numbers n ON n.title_id=s.id AND n.season=-1 AND n.number=-1 WHERE here>0 AND (?1=0 OR n.id=?1) ORDER BY n.id`, only)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NumberedShow{}
	for rows.Next() {
		var x NumberedShow
		var data string
		if err := rows.Scan(&x.ID, &data, &x.Kind, &x.Folder, &x.Created, &x.Episodes); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &x.Info); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// named reports whether a file's name says which episode it is, and of what.
func named(name string) bool {
	i, n := release.ParseShow(name)
	return i.Title != "" && (len(n.Episodes) > 0 || n.Date != "")
}

// NumberedEpisodes lists the episodes that have a file. Each argument narrows it down, unless it's 0.
func (s *Service) NumberedEpisodes(ctx context.Context, show, only, file int64) ([]NumberedEpisode, error) {
	if err := s.number(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT n.id,x.id,e.season,e.number,e.title,e.aired,c.id,e.link,c.title,c.target,c.size,c.linked_at FROM episodes e
		JOIN numbers n ON n.title_id=e.show_id AND n.season=e.season AND n.number=e.number
		JOIN numbers x ON x.title_id=e.show_id AND x.season=-1 AND x.number=-1
		JOIN episode_copies c ON c.show_id=e.show_id AND c.season=e.season AND c.number=e.number AND c.current=1
		WHERE e.link<>'' AND (?1=0 OR x.id=?1) AND (?2=0 OR n.id=?2) AND (?3=0 OR c.id=?3) ORDER BY x.id,e.season,e.number`, show, only, file)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NumberedEpisode{}
	for rows.Next() {
		var e NumberedEpisode
		var target string
		v := &e.Video
		if err := rows.Scan(&e.ID, &e.Show, &e.Season, &e.Number, &e.Title, &e.Aired, &v.ID, &v.Path, &v.Release, &target, &v.Size, &v.LinkedAt); err != nil {
			return nil, err
		}
		// A season pack says little about one episode, but the file inside it usually does.
		if name := strings.TrimSuffix(filepath.Base(target), filepath.Ext(target)); named(name) {
			v.Release = name
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
