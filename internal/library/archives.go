package library

import (
	"cachearr/internal/events"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/sports"
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
)

// asked marks an event that someone asked for together with others of its program. It gets one search, in its turn.
const asked = 2

const (
	mostAsked = 300 // events of a program that can be asked for in one go
	inTurns   = 10  // searches for these every five minutes, after everything that's new
)

// recent is how many years an event in a combat sport stays out of the archives.
const recent = 5

// collected says whether people get old events of a league too, so all it ever had is listed.
func (l *Following) collected() bool { return l.Sport == "Combat" && !l.Olympic }

// longAgo is the day before which such events are in the archives, and only looked for when someone asks.
func longAgo(now time.Time) string { return now.AddDate(-recent, 0, 0).Format(day) }

// ArchiveProgram is a program with something in the archives.
type ArchiveProgram struct {
	ID       string `json:"id"`
	LeagueID string `json:"leagueId"`
	Name     string `json:"name"`
	Events   int    `json:"events"` // in the archives
	All      int    `json:"all"`    // that are over, in the archives or not
	Ready    int    `json:"ready"`
	Left     int    `json:"left"` // could be asked for
	Queued   int    `json:"queued"`
	Ahead    bool   `json:"ahead"` // new ones are looked for as well
}

// archivePrograms counts what the programs of a league have, in one year or in all.
func (s *Service) archivePrograms(ctx context.Context, l *Following, year string) ([]*ArchiveProgram, error) {
	list, err := s.programEvents(ctx, l, "", year)
	if err != nil {
		return nil, err
	}
	at, out, old := map[string]*ArchiveProgram{}, []*ArchiveProgram{}, longAgo(s.Now().UTC())
	for _, e := range list {
		p := l.program(e.program)
		if p == nil {
			continue
		}
		a := at[p.ID]
		if a == nil {
			a = &ArchiveProgram{ID: p.ID, LeagueID: l.ID, Name: p.Name, Ahead: p.Action == sports.Grab}
			at[p.ID], out = a, append(out, a)
		}
		a.All++
		if e.Day < old {
			a.Events++
		}
		switch {
		case e.status == "available":
			a.Ready++
		case e.open():
			a.Left++
		case e.byHand == asked:
			a.Queued++
		}
	}
	out = slices.DeleteFunc(out, func(a *ArchiveProgram) bool { return a.Events == 0 })
	slices.SortFunc(out, func(a, b *ArchiveProgram) int { return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

// open says whether an event that's over is neither here nor being looked for. One that someone removed stays out.
func (e *sportRow) open() bool {
	return e.byHand >= 0 && (e.status == "skipped" || e.status == "stopped")
}

// programEvents lists what's over in a program, or in all of a league's.
func (s *Service) programEvents(ctx context.Context, l *Following, program, year string) (out []*sportRow, err error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name,home,away,day,program_id,status,by_hand FROM sport_events WHERE league_id=?1 AND gone=0 AND off=0 AND ends<=?2 AND (?3='' OR program_id=?3) AND (?4='' OR substr(day,1,4)=?4)", l.ID, s.Now().Unix(), program, year)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		e := &sportRow{}
		if err := rows.Scan(&e.ID, &e.Name, &e.Home, &e.Away, &e.Day, &e.program, &e.status, &e.byHand); err != nil {
			return nil, err
		}
		if !l.OnlyTeams || l.ours(&e.Event) != "" {
			out = append(out, e)
		}
	}
	return out, rows.Err()
}

func (s *Service) programOf(ctx context.Context, id string) (*Following, *Program, error) {
	var league string
	if err := s.db.QueryRowContext(ctx, "SELECT league_id FROM sport_programs WHERE id=?", id).Scan(&league); errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	} else if err != nil {
		return nil, nil, err
	}
	l, err := s.league(ctx, league)
	if err != nil {
		return nil, nil, err
	}
	return l, l.program(id), nil
}

// GetProgram asks for everything of a program that's over and isn't here yet, one search each, and may turn the
// program on for what's still to come.
func (s *Service) GetProgram(ctx context.Context, actor, id, year string, ahead bool) (int, error) {
	l, p, err := s.programOf(ctx, id)
	if err != nil {
		return 0, err
	}
	if !l.collected() {
		return 0, &Stop{"Only combat sports have archives."}
	}
	if msg, err := s.MissingSports(ctx); err != nil || msg != "" {
		return 0, cmp.Or(err, error(&Stop{msg}))
	}
	list, err := s.programEvents(ctx, l, id, year)
	if err != nil {
		return 0, err
	}
	list = slices.DeleteFunc(list, func(e *sportRow) bool { return !e.open() })
	if len(list) > mostAsked {
		return 0, integrations.FieldErrors{"year": "That's " + plural(len(list), "event") + ". Choose a year first, to get up to " + plural(mostAsked, "event") + " at a time."}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	for _, e := range list {
		if _, err := tx.ExecContext(ctx, "UPDATE sport_events SET by_hand=?,counted=CASE WHEN counted=0 THEN 2 ELSE counted END,status='wanted',note='Waiting for its turn.',next_at=? WHERE id=?", asked, s.Now().Unix(), e.ID); err != nil {
			return 0, err
		}
	}
	if ahead && p.Action != sports.Grab {
		if _, err := tx.ExecContext(ctx, "UPDATE sport_programs SET action='grab',chosen=1 WHERE id=?", id); err != nil {
			return 0, err
		}
	}
	if err := events.Add(ctx, tx, actor, "sport.archives", l.Name, strings.TrimSpace(p.Name+" "+year)+": "+plural(len(list), "event")); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if err := s.sortLeague(ctx, l.ID); err != nil {
		return 0, err
	}
	return len(list), s.queue.Add(ctx, jobs.Job{Type: jobSportDue, Key: jobSportDue + " now"})
}

// StopProgram takes back what was asked for with GetProgram and hasn't had its turn.
func (s *Service) StopProgram(ctx context.Context, id string) error {
	l, _, err := s.programOf(ctx, id)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE sport_events SET by_hand=0,status='skipped',note='',next_at=0 WHERE program_id=? AND by_hand=? AND status='wanted' AND NOT EXISTS (SELECT 1 FROM sport_files f WHERE f.event_id=sport_events.id)", id, asked); err != nil {
		return err
	}
	return s.sortLeague(ctx, l.ID)
}
