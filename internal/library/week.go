package library

import (
	"context"
	"time"

	"cachearr/internal/release"
)

// Tally is what came into the library on one day.
type Tally struct {
	Added    int   `json:"added"`    // the first file of a movie or an episode
	Replaced int   `json:"replaced"` // any file after that, whether the old one broke or a better one was found
	Bytes    int64 `json:"bytes"`    // downloaded for those
	Backups  int64 `json:"backups"`  // downloaded for backups, on every service
}

type Day struct {
	Date   string `json:"date"`
	Movies Tally  `json:"movies"`
	Shows  Tally  `json:"shows"`
	// Missing is how many files were short of backups at the end of the day.
	Missing Gaps `json:"missing"`
}

// arrive counts a file that came in. size is what was downloaded for it.
func arrive(ctx context.Context, tx execer, at int64, show bool, title string, ref release.Ref, backup bool, size int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO arrivals(at,show,title_id,season,number,kind,size) VALUES(?1,?2,?3,?4,?5,
		CASE WHEN ?6 THEN 'backup' WHEN EXISTS(SELECT 1 FROM arrivals WHERE title_id=?3 AND season=?4 AND number=?5 AND kind<>'backup') THEN 'again' ELSE 'first' END,?7)`,
		at, show, title, ref.Season, ref.Number, backup, size)
	return err
}

// Week counts the files of the last seven days, today included.
func (s *Service) Week(ctx context.Context) ([]Day, error) {
	now := s.Now()
	first := time.Date(now.Year(), now.Month(), now.Day()-6, 0, 0, 0, 0, now.Location())
	out := make([]Day, 7)
	at := map[string]*Day{}
	for n := range out {
		out[n].Date = first.AddDate(0, 0, n).Format(time.DateOnly)
		at[out[n].Date] = &out[n]
	}
	rows, err := s.db.QueryContext(ctx, "SELECT show,at,size,kind FROM arrivals WHERE at>=?", first.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var show bool
		var linked, size int64
		var kind string
		if err := rows.Scan(&show, &linked, &size, &kind); err != nil {
			return nil, err
		}
		d := at[time.Unix(linked, 0).In(now.Location()).Format(time.DateOnly)]
		if d == nil {
			continue
		}
		t := &d.Movies
		if show {
			t = &d.Shows
		}
		switch kind {
		case "backup":
			t.Backups += size
		case "first":
			t.Added++
			t.Bytes += size
		default:
			t.Replaced++
			t.Bytes += size
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, s.addGaps(ctx, out)
}
