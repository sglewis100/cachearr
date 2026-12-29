package library

import (
	"context"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/integrations"
)

const jobGaps = "library.gaps" // counts what's missing, apart from the backups' own job because that can run for hours

// Gaps counts files by how many backups they still need: how many need one, how many need two and
// so on. A file is counted once. Nil means it wasn't counted, or there's nowhere to keep backups.
type Gaps struct {
	Movies []int `json:"movies"`
	Shows  []int `json:"shows"` // by the episode
}

// backupPlaces lists the services a backup can be kept on, and the mounts as far as they matter for that.
func (s *Service) backupPlaces(ctx context.Context) (*tools, []integrations.Ready, error) {
	t := &tools{}
	mounts, err := s.conn.Ready(ctx, adapter.Mount)
	if err != nil {
		return nil, nil, err
	}
	for _, m := range mounts {
		if x, ok := m.Service.(adapter.Mounter); ok {
			t.mounts = append(t.mounts, x)
		}
	}
	services, err := s.places(ctx, t)
	t.blind = services
	return t, services, err
}

// gaps counts what's missing right now, complete files first.
func (s *Service) gaps(ctx context.Context) (movies, shows []int, _ error) {
	set, err := s.healthSettings(ctx)
	if err != nil || set.Backups == noBackups {
		return nil, nil, err
	}
	_, services, err := s.backupPlaces(ctx)
	if err != nil || len(services) < 2 {
		return nil, nil, err
	}
	most := len(services) - 1
	if set.Backups == oneBackup {
		most = 1
	}
	movies, shows = make([]int, most+1), make([]int, most+1)
	units, err := s.units(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, u := range units {
		in := movies
		if u.show {
			in = shows
		}
		for _, x := range u.slots {
			n := 0
			for _, d := range services {
				if x.lacks(d.ID, set.Backups) {
					n++
				}
			}
			in[min(n, most)]++
		}
	}
	return movies, shows, nil
}

// noteGaps keeps the count for today. The day's last one stays.
func (s *Service) noteGaps(ctx context.Context) error {
	movies, shows, err := s.gaps(ctx)
	if err != nil || movies == nil {
		return err
	}
	now := s.Now()
	day := now.Format(time.DateOnly)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM gaps WHERE day=? OR day<?", day, now.AddDate(-1, 0, 0).Format(time.DateOnly)); err != nil {
		return err
	}
	for show, list := range [][]int{movies, shows} {
		for n, files := range list {
			if _, err := tx.ExecContext(ctx, "INSERT INTO gaps(day,show,missing,files) VALUES(?,?,?,?)", day, show, n, files); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// addGaps fills in what's known for each day. Today, the last one, is counted afresh.
func (s *Service) addGaps(ctx context.Context, days []Day) error {
	at := map[string]*Gaps{}
	for n := range days[:len(days)-1] {
		at[days[n].Date] = &days[n].Missing
	}
	rows, err := s.db.QueryContext(ctx, "SELECT day,show,files FROM gaps WHERE day>=? AND missing>0 ORDER BY missing", days[0].Date)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var day string
		var show bool
		var files int
		if err := rows.Scan(&day, &show, &files); err != nil {
			return err
		}
		g := at[day]
		switch {
		case g == nil:
		case show:
			g.Shows = append(g.Shows, files)
		default:
			g.Movies = append(g.Movies, files)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	movies, shows, err := s.gaps(ctx)
	if movies != nil {
		days[len(days)-1].Missing = Gaps{movies[1:], shows[1:]}
	}
	return err
}
