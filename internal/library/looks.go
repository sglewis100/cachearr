package library

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
)

// After a person's search for a title, or a new file for a broken one, its missing backups are looked for
// right away. After any other search, only those of files that were just linked are; the usual rounds see
// to the rest.
const jobLook = "library.backup_look"

type lookRequest struct {
	ID      string
	Season  int      // or anySeason for all of them, and for movies
	Episode int      // or 0 for the whole season
	Fresh   bool     // only what nobody has looked for yet
	From    int      // the first season still to be done
	Found   int      // in the seasons done
	On      []string // the services they were found on
	Left    int
	Note    string
}

// Look is how such a search is going, or what came of it.
type Look struct {
	Season  int    `json:"season"` // or -1 for all
	Episode int    `json:"episode"`
	Working bool   `json:"working"`
	Note    string `json:"note"`
}

func (s *Service) looked(id string) *Look {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.looks[id]; ok {
		return &l
	}
	return nil
}

func (s *Service) showLook(q lookRequest, working bool, note string) {
	season := q.Season
	if season == anySeason {
		season = -1
	}
	s.mu.Lock()
	s.looks[q.ID] = Look{Season: season, Episode: q.Episode, Working: working, Note: note}
	s.mu.Unlock()
	s.hub.Publish(Topic)
	s.hub.Publish(ShowTopic)
}

func (s *Service) quiet(id string) {
	s.mu.Lock()
	delete(s.looks, id)
	s.mu.Unlock()
	s.hub.Publish(Topic)
	s.hub.Publish(ShowTopic)
}

// lacksBackups lists what a request covers that lacks backups. There are none if backups are off or can't be made.
func (s *Service) lacksBackups(ctx context.Context, q lookRequest) (out []*unit, services []integrations.Ready, mode string, _ error) {
	set, err := s.healthSettings(ctx)
	if err != nil || set.Backups == noBackups {
		return nil, nil, "", err
	}
	mode = set.Backups
	t, err := s.toolsFor(ctx, func(context.Context) (string, error) { return "", nil })
	var stop *Stop
	if errors.As(err, &stop) {
		return nil, nil, mode, nil
	} else if err != nil {
		return nil, nil, mode, err
	}
	if services, err = s.places(ctx, t); err != nil || len(services) < 2 {
		return nil, services, mode, err
	}
	all, err := s.units(ctx)
	if err != nil {
		return nil, nil, mode, err
	}
	for _, u := range all {
		if u.id != q.ID || u.show && (q.Season != anySeason && u.season != q.Season || u.season < q.From) || q.Fresh && u.next != 0 {
			continue
		}
		if q.Episode > 0 {
			u.alone = true
			u.slots = slices.DeleteFunc(u.slots, func(x *slot) bool { return x.ref.Number != q.Episode })
		}
		if u.incomplete(services, mode) {
			out = append(out, u)
		}
	}
	slices.SortFunc(out, func(a, b *unit) int { return a.season - b.season })
	return out, services, mode, nil
}

// alsoBackups lines up a search for the backups a title lacks. A person who asked is told if there are none.
func (s *Service) alsoBackups(ctx context.Context, q lookRequest, asked bool) error {
	list, services, _, err := s.lacksBackups(ctx, q)
	if err == nil && len(list) == 0 && asked && len(services) > 1 {
		some, err := s.anyLinked(ctx, q)
		if err != nil {
			return err
		}
		if some {
			s.showLook(q, false, "No backups were missing.")
			return nil
		}
	}
	if err != nil || len(list) == 0 {
		s.quiet(q.ID)
		return err
	}
	s.showLook(q, true, "Looking for backup copies.")
	return s.queueLook(ctx, q)
}

// anyLinked reports whether a request covers any files, as there's nothing to back up otherwise.
func (s *Service) anyLinked(ctx context.Context, q lookRequest) (some bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM movies WHERE id=?1 AND link<>'')
		OR EXISTS(SELECT 1 FROM episodes WHERE show_id=?1 AND link<>'' AND (?2=?4 OR season=?2) AND (?3=0 OR number=?3))`,
		q.ID, q.Season, q.Episode, anySeason).Scan(&some)
	return some, err
}

func (s *Service) queueLook(ctx context.Context, q lookRequest) error {
	priority := 15
	if q.Fresh { // nobody is waiting, so other titles go first
		priority = 5
	}
	err := s.queue.Add(ctx, jobs.Job{Type: jobLook, Payload: q, Key: fmt.Sprintf("%s:%s:%d:%d:%d:%t", jobLook, q.ID, q.Season, q.Episode, q.From, q.Fresh), Priority: priority, MaxAttempts: 1})
	if err != nil {
		s.quiet(q.ID)
	}
	return err
}

// wanting counts the backups still to be found.
func (u *unit) wanting(services []integrations.Ready, mode string) (n int, names []string) {
	for _, x := range u.slots {
		some := false
		for _, d := range services {
			if x.lacks(d.ID, mode) {
				n, some = n+1, true
				if !slices.Contains(names, d.Name) {
					names = append(names, d.Name)
				}
			}
			if some && mode == oneBackup {
				break
			}
		}
	}
	return n, names
}

// on counts the backups on each service.
func (u *unit) on(services []integrations.Ready) map[string]int {
	out := map[string]int{}
	for _, x := range u.slots {
		for _, d := range services {
			if x.have[d.ID] {
				out[d.Name]++
			}
		}
	}
	return out
}

// lookFor does one movie, or one season of a show at a time, so that other titles get their turn.
func (s *Service) lookFor(ctx context.Context, q lookRequest) error {
	ctx, cancel := context.WithTimeout(ctx, 7*time.Minute)
	defer cancel()
	inner, done, err := s.claimLow(ctx, q.ID)
	if err != nil {
		s.quiet(q.ID)
		return err
	}
	more, err := s.lookOnce(inner, &q)
	interrupted := inner.Err() != nil
	done()
	ctx = context.WithoutCancel(ctx)
	switch {
	case interrupted:
		s.showLook(q, false, "The search for backups was interrupted. Cachearr will continue by itself.")
		return nil
	case err != nil:
		s.showLook(q, false, "The search for backups ran into trouble. Cachearr will try again by itself.")
		return err
	case more:
		return s.queueLook(ctx, q)
	}
	s.showLook(q, false, q.outcome())
	s.hub.Publish(HealthTopic)
	return nil
}

func (s *Service) lookOnce(ctx context.Context, q *lookRequest) (more bool, _ error) {
	var b brake
	if err := s.saved(ctx, "brake", &b); err != nil {
		return false, err
	}
	if b.On {
		q.Note = "Backups wait until repairs start again. See File Health."
		return false, nil
	}
	list, services, mode, err := s.lacksBackups(ctx, *q)
	if err != nil || len(list) == 0 {
		return false, err
	}
	t, err := s.toolsFor(ctx, func(context.Context) (string, error) { return "", nil })
	if err != nil {
		return false, err
	}
	u := list[0]
	u.keen = !q.Fresh
	before, names := u.wanting(services, mode)
	where := ""
	if u.show && !u.alone {
		if where = fmt.Sprintf(" for season %d", u.season); u.season == 0 {
			where = " for the specials"
		}
	}
	had := u.on(services)
	s.showLook(*q, true, "Looking for backup copies"+where+" on "+strings.Join(names, " and ")+".")
	if err := s.fillUnit(ctx, t, u, services, mode); err != nil {
		return false, err
	}
	left, names := u.wanting(services, mode)
	for name, n := range u.on(services) {
		if n > had[name] && !slices.Contains(q.On, name) {
			q.On = append(q.On, name)
		}
	}
	slices.Sort(q.On)
	q.Found, q.Left, q.From = q.Found+before-left, q.Left+left, u.season+1
	if left > 0 {
		q.Note = strings.Replace(u.note, " there", "", 1)
		if !u.show || u.alone {
			q.Note = "On " + strings.Join(names, " and ") + ": " + u.note
		}
	}
	return len(list) > 1, nil
}

func (q *lookRequest) outcome() string {
	var out []string
	where := ""
	if n := len(q.On); n == 1 {
		where = " on " + q.On[0]
	} else if n > 1 {
		where = ", on " + strings.Join(q.On[:n-1], ", ") + " and " + q.On[n-1]
	}
	switch q.Found {
	case 0:
		if q.Left > 0 {
			out = append(out, "No new backups found.")
		}
	case 1:
		out = append(out, "Added 1 backup"+where+".")
	default:
		out = append(out, fmt.Sprintf("Added %d backups%s.", q.Found, where))
	}
	if q.Note != "" {
		out = append(out, q.Note)
	}
	if q.Left > 0 {
		out = append(out, fmt.Sprintf("%d still to find. Cachearr will keep looking.", q.Left))
	} else if q.Found > 0 {
		out = append(out, "Every backup is in place.")
	}
	return strings.Join(out, " ")
}
