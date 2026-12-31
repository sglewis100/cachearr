package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
)

// tasks are the jobs on the Tasks page, in order. The ones a person can start search nothing and add
// nothing to a debrid account.
var tasks = []struct {
	id, job string
	now     bool
}{
	{"services", "integration.check_all", true},
	{"files", "library.health", true},
	{"shows", "show.refresh", true},
	{"movies", "movie.refresh", true},
	{"viewing", "viewing.sync", true},
	{"lists", "lists.refresh", true},
	{"renames", "library.rename", true},
	{"cleanup", "maintenance", true},
	{"wanted-movies", "movie.due", false},
	{"wanted-episodes", "show.due", false},
	{"sports", "sports.read", false},
	{"wanted-events", "sports.due", false},
	{"sports-files", "sports.files", false},
	{"backups", "library.backups", false},
	{"upgrades", "library.upgrades", false},
}

type taskRow struct {
	ID    string `json:"id"`
	Now   bool   `json:"now"`   // a person can start it
	Every int64  `json:"every"` // seconds
	When  string `json:"when"`  // for app backups instead
	jobs.Task
}

func (s *Server) tasks(_ http.ResponseWriter, r *request) (any, error) {
	all, err := s.Jobs.Tasks(r.Context())
	if err != nil {
		return nil, err
	}
	out, sports := []taskRow{}, s.Library.SportsOn(r.Context())
	for _, t := range tasks {
		if strings.HasPrefix(t.job, "sports.") && !sports {
			continue
		}
		x, ok := all[t.job]
		if !ok {
			continue
		}
		if t.id == "services" { // its turns only check the ones that are due
			due, err := s.Integrations.NextCheck(r.Context())
			if err != nil {
				return nil, err
			}
			for step := int64(x.Every.Seconds()); x.Next > 0 && step > 0 && x.Next < due; {
				x.Next += step
			}
		}
		out = append(out, taskRow{ID: t.id, Now: t.now, Every: int64(x.Every.Seconds()), Task: x})
	}
	b, err := s.appBackupTask(r)
	return append(out, b), err
}

// appBackupTask sums up the places Cachearr is backed up to, as each has a schedule of its own.
func (s *Server) appBackupTask(r *request) (taskRow, error) {
	t := taskRow{ID: "app-backups"}
	st, err := s.Copies.State(r.Context())
	if err != nil {
		return t, err
	}
	t.Running = st.Doing != ""
	when, saved, bad := []string{}, 0, []string{}
	for _, p := range st.Places {
		if p.When == "off" || !st.Password {
			continue
		}
		say := "Daily at "
		if p.When == "weekly" {
			say = time.Weekday(p.Day).String() + "s at "
		}
		if at, err := time.Parse("15:04", p.Time); err == nil {
			say += at.Format("3:04 PM")
		}
		if len(when) == 0 || when[len(when)-1] != say {
			when = append(when, say)
		}
		if p.Next > 0 && (t.Next == 0 || p.Next < t.Next) {
			t.Next = p.Next
		}
		t.At = max(t.At, p.At, p.Tried)
		if p.Error != "" {
			bad = append(bad, p.Name+": "+p.Error)
		} else if p.At > 0 {
			saved++
		}
	}
	switch {
	case len(when) == 0:
		t.When, t.Text = "Off", "No schedule is set"
	case len(when) == 1:
		t.When = when[0]
	default:
		t.When = "Each place has its own schedule"
	}
	switch {
	case len(bad) > 0:
		t.State, t.Text, t.Page = "error", strings.Join(bad, " "), "/settings/backups"
	case saved == 1:
		t.State, t.Text = "ok", "Saved to 1 place"
	case saved > 1:
		t.State, t.Text = "ok", fmt.Sprintf("Saved to %d places", saved)
	}
	return t, nil
}

func (s *Server) runTask(_ http.ResponseWriter, r *request) (any, error) {
	for _, t := range tasks {
		if t.id == r.PathValue("id") && t.now {
			return map[string]bool{"ok": true}, s.Jobs.RunNow(r.Context(), t.job)
		}
	}
	return nil, integrations.ErrNotFound
}
