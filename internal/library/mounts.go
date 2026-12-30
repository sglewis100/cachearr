package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/events"
	"cachearr/internal/files"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/release"
)

// A debrid service can get a mount of its own later, or go back to a shared one. The files on it then
// have another path, and the library follows them there.

const strayFor = time.Hour // how long a mount may take to show a file before it's given up on

// kinds lists every debrid service that a mount can add to.
var kinds = []string{"torbox", "realdebrid", "alldebrid"}

func width(m adapter.Mounter) (n int) {
	for _, k := range kinds {
		if m.Serves(k) {
			n++
		}
	}
	return n
}

// mountFor returns the mount that adds to a debrid service, or nil. A Decypharr with fewer services
// comes first, because a release has only one path in each.
func (t *tools) mountFor(service string) adapter.Mounter {
	var best adapter.Mounter
	for _, m := range t.mounts {
		if !m.Serves(service) {
			continue
		}
		if best == nil {
			best = m
			continue
		}
		_, a := best.(adapter.Locator)
		_, b := m.(adapter.Locator)
		if a && b && width(m) < width(best) {
			best = m
		}
	}
	return best
}

// joint reports whether a service's mount also shows what other services hold.
func (t *tools) joint(service string) bool {
	m := t.mountFor(service)
	return m != nil && width(m) > 1
}

func (s *Service) mounts(ctx context.Context) (*tools, []integrations.Ready, error) {
	t := &tools{}
	list, err := s.conn.Ready(ctx, adapter.Mount)
	for _, m := range list {
		if x, ok := m.Service.(adapter.Mounter); ok {
			t.mounts = append(t.mounts, x)
		}
	}
	if all, err := s.conn.Ready(ctx, adapter.Debrid); err == nil {
		t.addOwn(all)
	}
	return t, list, err
}

// moved is a file whose path may have changed: a linked one, or a backup.
type moved struct {
	show             bool
	spare            int64 // the row of a backup, or 0
	id, link, target string
	size             int64
	serviceID        string
	hash, title      string
	parts            []piece
}

func (s *Service) everyFile(ctx context.Context) ([]*moved, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT 0,0,m.id,m.link,c.target,c.size,c.service_id,c.hash,c.title,'' FROM movies m JOIN copies c ON c.movie_id=m.id AND c.current=1 WHERE m.link<>'' AND c.service_id<>''
		UNION ALL SELECT DISTINCT 1,0,e.show_id,e.link,c.target,c.size,c.service_id,c.hash,c.title,c.parts FROM episodes e
			JOIN episode_copies c ON c.show_id=e.show_id AND c.season=e.season AND c.number=e.number AND c.current=1 WHERE e.link<>'' AND c.service_id<>''
		UNION ALL SELECT 0,id,title_id,'',target,size,service_id,hash,title,parts FROM backups`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*moved
	for rows.Next() {
		f, parts := &moved{}, ""
		if err := rows.Scan(&f.show, &f.spare, &f.id, &f.link, &f.target, &f.size, &f.serviceID, &f.hash, &f.title, &parts); err != nil {
			return nil, err
		}
		f.parts = unpacked(parts)
		out = append(out, f)
	}
	return out, rows.Err()
}

// astray lists the files that aren't in the mount that now serves their debrid service.
func (s *Service) astray(ctx context.Context, t *tools) (list []*moved, types map[string]integrations.Ready, _ error) {
	all, err := s.conn.Ready(ctx, adapter.Debrid)
	if err != nil {
		return nil, nil, err
	}
	types = map[string]integrations.Ready{}
	for _, d := range all {
		types[d.ID] = d
	}
	if list, err = s.everyFile(ctx); err != nil {
		return nil, nil, err
	}
	return slices.DeleteFunc(list, func(f *moved) bool {
		m := t.mountFor(types[f.serviceID].Type)
		return m == nil || release.IsNZB(f.hash) || within(f.target, m.Root())
	}), types, nil
}

type stray struct{ since, next int64 }

// follow gives files the path they have in the mount that now serves their debrid service. Nothing is added
// to any account. It returns the paths that can't be read and may still turn up in the new mount.
func (s *Service) follow(ctx context.Context) (map[string]bool, error) {
	t, _, err := s.mounts(ctx)
	if err != nil {
		return nil, err
	}
	list, types, err := s.astray(ctx, t)
	if err != nil || len(list) == 0 {
		s.strays = nil
		return nil, err
	}
	defer s.hub.Publish(HealthTopic)
	defer s.hub.Publish(integrations.Topic)
	whole := ctx
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	groups := map[string][]*moved{}
	var order []string
	for _, f := range list {
		key := f.serviceID + " " + f.hash
		if groups[key] == nil {
			order = append(order, key)
		}
		groups[key] = append(groups[key], f)
	}
	was := s.strays
	s.strays = map[string]stray{}
	ready := map[string]bool{} // mounts that show anything at all
	for _, key := range order {
		root := t.mountFor(types[groups[key][0].serviceID].Type).Root()
		if _, known := ready[root]; !known {
			names, err := files.List(ctx, root)
			ready[root] = err == nil && len(names) > 0
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var fail error
	waiting, count, lost := map[string]bool{}, map[string]int{}, 0
	slots, now := make(chan struct{}, 3), s.Now().Unix()
	for _, key := range order {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			group := groups[key]
			d := types[group[0].serviceID]
			m := t.mountFor(d.Type)
			x := was[key]
			left := group
			var err error
			if ctx.Err() == nil && ready[m.Root()] && x.next <= now {
				var sure bool
				left, sure, err = s.rehome(ctx, m, d.Type, group)
				if sure && len(left) > 0 {
					if x.since == 0 {
						x.since = now
					}
					x.next = now + int64(round/time.Second) - 60
					if x.since <= now-int64(strayFor/time.Second) {
						x.next = now + 6*3600
					}
				}
			}
			late := x.since > 0 && x.since <= now-int64(strayFor/time.Second)
			dead := false
			if len(left) > 0 && whole.Err() == nil {
				dead = files.Prove(whole, left[0].target) != nil
			}
			mu.Lock()
			defer mu.Unlock()
			fail = errors.Join(fail, err)
			if n := len(group) - len(left); n > 0 {
				count[d.Name] += n
				s.hub.Publish(integrations.Topic)
			}
			if len(left) == 0 {
				return
			}
			s.strays[key] = x
			if !dead || whole.Err() != nil {
				return
			}
			for _, f := range left {
				if !late {
					waiting[f.target] = true
				} else if f.spare > 0 { // then a new one is looked for
					lost++
					fail = errors.Join(fail, s.lose(whole, f.spare))
				}
			}
		})
	}
	wg.Wait()
	for name, n := range count {
		if n > 0 {
			fail = errors.Join(fail, events.Add(whole, s.db, events.System, "health.moved", name, fmt.Sprint(n)))
		}
	}
	if lost > 0 {
		fail = errors.Join(fail, events.Add(whole, s.db, events.System, "health.astray", "", fmt.Sprint(lost)))
	}
	return waiting, fail
}

func (s *Service) lose(ctx context.Context, row int64) error {
	var id string
	var season int
	err := s.db.QueryRowContext(ctx, "SELECT title_id,season FROM backups WHERE id=?", row).Scan(&id, &season)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	err = errors.Join(err, s.drop(ctx, s.db, row, id, season))
	s.recounted(ctx, id)
	return err
}

// rehome finds one release in a mount and moves its files there. It returns those it couldn't move, and
// whether that's because the mount surely doesn't have them.
func (s *Service) rehome(ctx context.Context, m adapter.Mounter, service string, group []*moved) (left []*moved, sure bool, _ error) {
	hash, title := group[0].hash, group[0].title
	var dir, on string
	var err error
	if x, ok := m.(adapter.Locator); ok {
		dir, on, err = x.Locate(ctx, hash, title)
	} else {
		dir, err = m.Find(ctx, hash, title, true)
	}
	if err != nil { // the mount's trouble, which its own check reports
		return group, false, nil
	}
	if dir == "" || on != "" && on != service || on == "" && width(m) > 1 {
		return group, true, nil
	}
	list, err := files.Walk(ctx, dir)
	if err != nil || len(list) == 0 {
		return group, false, nil
	}
	proven := false
	for n, f := range group {
		target, parts, ok := f.within(dir, list)
		if !ok {
			left, sure = append(left, f), true
			continue
		}
		// Backups of one release are the same item, so reading one of them is enough.
		if f.spare == 0 || !proven {
			var no *adapter.Refused
			if err := proveParts(ctx, target, parts, false); errors.As(err, &no) {
				left, sure = append(left, f), true
				continue
			} else if err != nil {
				return append(left, group[n:]...), false, nil
			}
			proven = true
		}
		ok, err := s.repoint(ctx, f, target, parts)
		if err != nil {
			return append(left, group[n:]...), false, err
		}
		if !ok {
			left = append(left, f)
		}
	}
	return left, sure, nil
}

// within finds a file, and the parts that go with it, among those of its release in another mount.
func (f *moved) within(dir string, list []adapter.File) (target string, parts []piece, ok bool) {
	find := func(target string, size int64) string {
		var same *adapter.File
		for i, x := range list {
			if x.Size != size || filepath.Base(x.Name) != filepath.Base(target) {
				continue
			}
			if whole := strings.HasSuffix(target, "/"+x.Name); same == nil || whole && len(x.Name) > len(same.Name) {
				same = &list[i]
			}
		}
		if same == nil {
			return ""
		}
		return filepath.Join(dir, same.Name)
	}
	if len(f.parts) == 0 {
		target = find(f.target, f.size)
		return target, nil, target != ""
	}
	for _, p := range f.parts {
		to := find(p.Target, p.Size)
		if to == "" {
			return "", nil, false
		}
		parts = append(parts, piece{to, p.Size})
	}
	return parts[0].Target, parts, true
}

// repoint gives one file its new path. A linked file may be playing: it's the same file, and what's open
// stays open. It returns false if something else is being done to the title.
func (s *Service) repoint(ctx context.Context, f *moved, target string, parts []piece) (bool, error) {
	set := " SET target=?,check_at=CASE WHEN health='' THEN check_at ELSE 0 END WHERE target=?" // those in trouble are read again right away
	if f.spare > 0 {
		_, err := s.db.ExecContext(ctx, "UPDATE backups"+partsSet(set)+" AND id=?", target, packed(parts), f.target, f.spare)
		return err == nil, err
	}
	s.moving.Lock()
	defer s.moving.Unlock()
	inner, done, ok := s.claimIdle(ctx, f.id)
	if !ok {
		return false, nil
	}
	defer done()
	table, owner := "copies", "movie_id"
	if f.show {
		table, owner = "episode_copies", "show_id"
	}
	var still int // it may have been replaced or removed just now
	if err := s.db.QueryRowContext(inner, "SELECT COUNT(*) FROM "+table+" WHERE target=? AND "+owner+"=? AND current=1", f.target, f.id).Scan(&still); err != nil || still == 0 {
		return still == 0 && err == nil, err
	}
	if err := linkAll(target, f.link, parts); err != nil {
		s.log.Warn("a link couldn't be moved to the new mount", "link", f.link, "error", err)
		return false, nil
	}
	args := []any{target, f.target, f.id}
	if f.show {
		set, args = partsSet(set), []any{target, packed(parts), f.target, f.id}
	}
	_, err := s.db.ExecContext(context.WithoutCancel(inner), "UPDATE "+table+set+" AND "+owner+"=? AND current=1", args...)
	return err == nil, err
}

func partsSet(set string) string { return strings.Replace(set, "target=?,", "target=?,parts=?,", 1) }

// MountsChanged looks at the files soon after someone changed the mounts.
func (s *Service) MountsChanged(ctx context.Context) error {
	return s.queue.Add(ctx, jobs.Job{Type: jobHealth, Key: jobHealth, Priority: 10})
}

// Spread says which mount a debrid service uses.
type Spread struct {
	Type    string   `json:"type"`
	Service string   `json:"service"`
	Mount   string   `json:"mount"`   // "" if none adds to it
	With    []string `json:"with"`    // other services in use that share it
	Also    []string `json:"also"`    // other mounts that show its files too
	Files   int      `json:"files"`   // linked files and backups there
	Waiting int      `json:"waiting"` // of these, still at their path in another mount
}

func (s *Service) Spread(ctx context.Context) ([]Spread, error) {
	t, list, err := s.mounts(ctx)
	if err != nil {
		return nil, err
	}
	all, err := s.conn.Ready(ctx, adapter.Debrid)
	if err != nil {
		return nil, err
	}
	every, err := s.everyFile(ctx)
	if err != nil {
		return nil, err
	}
	away, _, err := s.astray(ctx, t)
	if err != nil {
		return nil, err
	}
	out := []Spread{}
	for _, d := range all {
		if ownUsenet(&d) { // it brings its own mount
			continue
		}
		x := Spread{Type: d.Type, Service: d.Name, With: []string{}, Also: []string{}}
		mine := t.mountFor(d.Type)
		for _, m := range list {
			if o, ok := m.Service.(adapter.Mounter); !ok || !o.Serves(d.Type) {
				continue
			} else if o == mine {
				x.Mount = m.Name
			} else {
				x.Also = append(x.Also, m.Name)
			}
		}
		for _, o := range all {
			if o.ID != d.ID && mine != nil && t.mountFor(o.Type) == mine {
				x.With = append(x.With, o.Name)
			}
		}
		for _, f := range every {
			if f.serviceID == d.ID {
				x.Files++
			}
		}
		for _, f := range away {
			if f.serviceID == d.ID {
				x.Waiting++
			}
		}
		out = append(out, x)
	}
	return out, nil
}
