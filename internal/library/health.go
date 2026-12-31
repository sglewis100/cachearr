package library

import (
	"cachearr/internal/timing"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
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
	"cachearr/internal/naming"
	"cachearr/internal/release"
	"cachearr/internal/remote"
)

const (
	jobHealth   = "library.health"
	HealthTopic = "health"

	suspect = "suspect" // failed once
	broken  = "broken"
	wrong   = "wrong" // it plays, but a person said it's the wrong thing

	round       = 10 * time.Minute // between rounds of other work
	readFor     = 3 * time.Minute  // how long one round goes on reading files that seem fine
	torboxKeeps = 30 * 24 * time.Hour
	keepAlive   = 21 * 24 * time.Hour // a read this often keeps an item from running out there
)

// HealthSettings are the choices about checking linked files.
type HealthSettings struct {
	Check       bool   `json:"check"`
	Days        int    `json:"days"`        // to read every file once
	Repair      bool   `json:"repair"`      // replace broken files without asking
	Backups     string `json:"backups"`     // none, one, or all: a copy on every other service
	Upgrades    string `json:"upgrades"`    // on or off
	UpgradeDays int    `json:"upgradeDays"` // how long after its release a title is still upgraded, or 0 for always
}

// brake stops repairs when so much fails at once that the files are hardly to blame.
type brake struct {
	On   bool   `json:"on"`
	At   int64  `json:"at"`
	From int64  `json:"from"` // failures before this were already looked at by a person
	Text string `json:"text"`
	Help bool   `json:"help,omitempty"` // they were read again, too many still failed, and only a person can say what now
	In   int    `json:"in,omitempty"`   // how many files their backup stands in for
	Look bool   `json:"look,omitempty"` // a person wants what failed read right now, and replaced if it fails again
}

// again is when the files that failed are all read once more.
func (s *Service) again(b *brake) int64 { return b.At + int64(s.Timing.For(timing.Pause)/time.Second) }

// many reports whether so much failed that the files are hardly to blame.
func (s *Service) many(files, releases, all int) bool {
	return releases >= 3 && files >= 5 && (files >= s.Timing.Number(timing.Brake) || files*20 > all)
}

func (s *Service) saved(ctx context.Context, key string, v any) error {
	var text string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=?", key).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(text), v)
}

func save(ctx context.Context, db execer, key string, v any) error {
	b, _ := json.Marshal(v)
	_, err := db.ExecContext(ctx, "INSERT INTO settings VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, string(b))
	return err
}

func (s *Service) healthSettings(ctx context.Context) (HealthSettings, error) {
	c := HealthSettings{Check: true, Days: 30, Repair: true, Backups: allBackups, Upgrades: "on"}
	return c, s.saved(ctx, "health", &c)
}

func (s *Service) SaveHealthSettings(ctx context.Context, actor string, c HealthSettings) (HealthSettings, error) {
	if c.Days < 1 || c.Days > 365 {
		return c, integrations.FieldErrors{"days": "Enter a number of days from 1 to 365."}
	}
	if c.Backups == "" || c.Upgrades == "" { // a page from before this choice existed
		old, err := s.healthSettings(ctx)
		if err != nil {
			return c, err
		}
		c.Backups, c.Upgrades = cmp.Or(c.Backups, old.Backups), cmp.Or(c.Upgrades, old.Upgrades)
		c.UpgradeDays = old.UpgradeDays
	}
	if !slices.Contains([]string{noBackups, oneBackup, allBackups}, c.Backups) {
		return c, integrations.FieldErrors{"backups": "Choose how many backups to keep."}
	}
	if c.Upgrades != "on" && c.Upgrades != "off" {
		return c, integrations.FieldErrors{"upgrades": "Choose on or off."}
	}
	if c.UpgradeDays < 0 || c.UpgradeDays > 3650 {
		return c, integrations.FieldErrors{"upgradeDays": "Enter a number of days up to 3650, or 0 to never stop."}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return c, err
	}
	defer tx.Rollback()
	if err := errors.Join(save(ctx, tx, "health", c), events.Add(ctx, tx, actor, "settings.health_changed", "", "")); err != nil {
		return c, err
	}
	defer s.hub.Publish(HealthTopic)
	return c, tx.Commit()
}

// linked is one link in the library, and the file behind it. A file can hold several episodes.
type linked struct {
	show                         bool
	spare                        int64 // the row of a backup, or 0 for a file that's linked
	id, name                     string
	season                       int
	refs                         []release.Ref
	link, target                 string
	parts                        []piece
	manual                       bool
	seconds                      int
	sure                         int
	serviceID, service           string
	hash, title                  string
	health, trouble              string
	since, okAt, lookedAt, dueAt int64
	passes, repairs              int
	err                          error // from the latest look
}

func (f *linked) bad() bool { return f.health == broken || f.health == wrong }

func (f *linked) label() string {
	if f.show {
		return release.Label(f.refs)
	}
	return ""
}

func (s *Service) linkedFiles(ctx context.Context) ([]*linked, error) {
	const c = "c.target,c.service_id,c.service,c.hash,c.title,c.health,c.trouble,c.since,c.ok_at,c.looked_at,c.check_at,c.passes,c.repairs"
	rows, err := s.db.QueryContext(ctx, `SELECT 0,m.id,m.title,0,0,m.link,`+c+`,'',0,1,0 FROM movies m JOIN copies c ON c.movie_id=m.id AND c.current=1 WHERE m.link<>''
		UNION ALL SELECT 1,x.id,x.title,e.season,e.number,e.link,`+c+`,c.parts,c.manual,c.seconds,c.sure FROM episodes e JOIN shows x ON x.id=e.show_id
		JOIN episode_copies c ON c.show_id=e.show_id AND c.season=e.season AND c.number=e.number AND c.current=1 WHERE e.link<>'' ORDER BY 1,2,4,5`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*linked
	byLink := map[string]*linked{}
	for rows.Next() {
		f, number, parts := &linked{}, 0, ""
		if err := rows.Scan(&f.show, &f.id, &f.name, &f.season, &number, &f.link, &f.target, &f.serviceID, &f.service, &f.hash, &f.title, &f.health, &f.trouble,
			&f.since, &f.okAt, &f.lookedAt, &f.dueAt, &f.passes, &f.repairs, &parts, &f.manual, &f.seconds, &f.sure); err != nil {
			return nil, err
		}
		f.parts = unpacked(parts)
		if old := byLink[f.link]; old != nil {
			f = old
		} else {
			out, byLink[f.link] = append(out, f), f
		}
		if f.show {
			f.refs = append(f.refs, release.Ref{Season: f.season, Number: number})
		}
	}
	return out, rows.Err()
}

// mark saves what a look found, unless the file was replaced in the meantime.
func (s *Service) mark(ctx context.Context, db execer, f *linked) error {
	if f.spare > 0 {
		_, err := db.ExecContext(ctx, "UPDATE backups SET health=?,trouble=?,since=?,ok_at=?,looked_at=?,check_at=?,passes=? WHERE id=?", f.health, f.trouble, f.since, f.okAt, f.lookedAt, f.dueAt, f.passes, f.spare)
		return err
	}
	table, owner := "copies", "movie_id"
	if f.show {
		table, owner = "episode_copies", "show_id"
	}
	_, err := db.ExecContext(ctx, "UPDATE "+table+" SET health=?,trouble=?,since=?,ok_at=?,looked_at=?,check_at=?,passes=?,repairs=? WHERE current=1 AND "+owner+"=? AND target=?",
		f.health, f.trouble, f.since, f.okAt, f.lookedAt, f.dueAt, f.passes, f.repairs, f.id, f.target)
	return err
}

func (s *Service) tellPages(f *linked) {
	s.hub.Publish(HealthTopic)
	if f.show {
		s.hub.Publish(ShowTopic)
	} else {
		s.hub.Publish(Topic)
	}
}

func (s *Service) record(ctx context.Context, db execer, f *linked, actor, what, detail string) error {
	kind := "movie."
	if f.show {
		kind = "show."
		detail = strings.TrimSuffix(f.label()+": "+detail, ": ")
	}
	return events.AddAbout(ctx, db, f.id, part(f.refs...), actor, kind+what, f.name, detail)
}

// patrol is one round of checks.
type patrol struct {
	*Service
	set       HealthSettings
	list      []*linked
	spares    []*linked                  // backups
	names     map[string]map[string]bool // what each mount folder holds
	trouble   string                     // why some files are left out
	forgetful []forgetful                // the mounts that can be stuck on a file

	mu    sync.Mutex
	stuck map[string]string // mounts by the files that they refuse right away
	works map[string]string // by service: "" if it works, or what's wrong with it
	one   map[string]*sync.Mutex
}

func (s *Service) newPatrol(ctx context.Context) (*patrol, error) {
	p := &patrol{Service: s, names: map[string]map[string]bool{}, works: map[string]string{}, stuck: map[string]string{}, one: map[string]*sync.Mutex{}}
	var err error
	if p.set, err = s.healthSettings(ctx); err != nil {
		return nil, err
	}
	if p.list, err = s.linkedFiles(ctx); err != nil {
		return nil, err
	}
	if p.spares, err = s.spareFiles(ctx); err != nil {
		return nil, err
	}
	return p, s.saved(ctx, stuckFiles, &p.stuck)
}

func (p *patrol) all() []*linked { return slices.Concat(p.list, p.spares) }

// open looks at the mount and the library folders. If they aren't there, nothing can be said about any file.
func (p *patrol) open(ctx context.Context) error {
	mounts, err := p.conn.Ready(ctx, adapter.Mount)
	if err != nil {
		return err
	}
	for _, m := range mounts {
		x, ok := m.Service.(adapter.Mounter)
		if !ok {
			continue
		}
		inside := func(f *linked) bool { return within(f.target, x.Root()) }
		matters := slices.ContainsFunc(p.list, inside)
		if !matters && !slices.ContainsFunc(p.spares, inside) {
			continue
		}
		names, err := files.List(ctx, x.Root())
		if (err != nil || len(names) == 0) && !matters { // nothing can be said about these backups
			p.spares = slices.DeleteFunc(p.spares, inside)
			continue
		}
		if err != nil || len(names) == 0 { // the files in other mounts can still be looked at
			p.trouble = m.Name + "'s mount is empty or can't be read."
			p.list, p.spares = slices.DeleteFunc(p.list, inside), slices.DeleteFunc(p.spares, inside)
			if len(p.list) == 0 {
				return &remote.Outage{Message: p.trouble}
			}
			continue
		}
		has := map[string]bool{}
		for _, n := range names {
			has[n] = true
		}
		p.names[x.Root()] = has
		if m.Type == "decypharr" {
			p.forgetful = append(p.forgetful, forgetful{x.Root(), m.Name})
		}
	}
	set, err := p.Settings(ctx)
	if err != nil {
		return err
	}
	for _, dir := range []string{set.Folder, set.Shows} {
		if !slices.ContainsFunc(p.list, func(f *linked) bool { return dir != "" && within(f.link, dir) }) {
			continue
		}
		if names, err := files.List(ctx, dir); err != nil || len(names) == 0 {
			return &remote.Outage{Message: "The library folder " + dir + " is empty or can't be read."}
		}
	}
	return nil
}

func within(path, dir string) bool { return strings.HasPrefix(path, dir+"/") }

// gone reports whether a file's release is no longer in the mount. That costs nothing to find out.
func (p *patrol) gone(f *linked) bool {
	for root, has := range p.names {
		if within(f.target, root) {
			first, _, _ := strings.Cut(strings.TrimPrefix(f.target, root+"/"), "/")
			return !has[first]
		}
	}
	return false
}

// follows looks up where a link is now. It reports false if it was renamed since this round began.
func (p *patrol) follows(ctx context.Context, f *linked) bool {
	var link string
	q, args := "SELECT link FROM movies WHERE id=?", []any{f.id}
	if f.show && len(f.refs) > 0 {
		q, args = "SELECT link FROM episodes WHERE show_id=? AND season=? AND number=?", []any{f.id, f.refs[0].Season, f.refs[0].Number}
	}
	if err := p.db.QueryRowContext(ctx, q, args...).Scan(&link); err != nil || link == "" || link == f.link {
		return err == nil && link != ""
	}
	f.link = link
	return false
}

// read tries the file twice, putting back a link that was deleted.
func (p *patrol) read(ctx context.Context, f *linked) error {
	if f.spare == 0 && !allThere(f.link, f.parts) && p.follows(ctx, f) && proveAll(ctx, f.target, f.parts) == nil {
		if err := os.MkdirAll(filepath.Dir(f.link), 0o775); err == nil {
			if err := linkAll(f.target, f.link, f.parts); err == nil {
				p.record(ctx, p.db, f, events.System, "relinked", "")
			}
		}
	}
	at := time.Now()
	err := proveAll(ctx, f.link, f.parts)
	took := time.Since(at)
	if err != nil && ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-time.After(p.Pause):
			at = time.Now()
			err = proveAll(ctx, f.link, f.parts)
			took = time.Since(at)
		}
	}
	if ctx.Err() == nil {
		p.note(f, err, took)
	}
	return err
}

// serviceTrouble says what's wrong with a file's debrid service or its mount, or "" if other files there can be read.
func (p *patrol) serviceTrouble(ctx context.Context, f *linked) string {
	p.mu.Lock()
	one := p.one[f.serviceID]
	if one == nil {
		one = &sync.Mutex{}
		p.one[f.serviceID] = one
	}
	p.mu.Unlock()
	one.Lock() // the first to ask finds out for all
	defer one.Unlock()
	p.mu.Lock()
	text, known := p.works[f.serviceID+"\n"+f.hash]
	p.mu.Unlock()
	if known {
		return text
	}
	text = p.findTrouble(ctx, f)
	p.mu.Lock()
	p.works[f.serviceID+"\n"+f.hash] = text
	p.mu.Unlock()
	return text
}

func (p *patrol) findTrouble(ctx context.Context, f *linked) string {
	all, _ := p.conn.Ready(ctx, adapter.Debrid)
	for _, d := range all {
		if d.ID == f.serviceID {
			if h := d.Service.Check(ctx); h.State == adapter.Failed {
				return h.Message
			}
		}
	}
	// Those read longest ago come first, since the mount may still remember recent ones.
	others := slices.DeleteFunc(p.all(), func(o *linked) bool { return o.serviceID != f.serviceID })
	slices.SortStableFunc(others, func(a, b *linked) int { return int(a.okAt - b.okAt) })
	seen, failed := map[string]bool{f.hash: true}, 0
	for _, o := range others {
		if o.serviceID != f.serviceID || o.health != "" || seen[o.hash] || p.gone(o) {
			continue
		}
		seen[o.hash] = true
		if files.Prove(ctx, o.target) == nil {
			return ""
		}
		if failed++; failed == 3 {
			break
		}
	}
	if failed >= 2 {
		return "Other files on " + f.service + " can't be read either."
	}
	return ""
}

// look reads one file and decides what that says about it. It returns true if the file has now failed
// often enough to be believed.
func (p *patrol) look(ctx context.Context, f *linked, now bool) (confirmed bool, _ error) {
	f.err = p.read(ctx, f)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	at := p.Now()
	f.lookedAt = at.Unix()
	if f.err == nil {
		was := f.health
		if was == wrong { // that it plays doesn't make it right
			f.okAt = f.lookedAt
			return false, p.mark(ctx, p.db, f)
		}
		f.okAt, f.passes = f.lookedAt, f.passes+1
		next := time.Duration(p.set.Days) * 24 * time.Hour
		if f.passes == 1 { // new files, and those that failed lately, are looked at sooner
			next = min(next, 7*24*time.Hour)
		}
		if f.spare > 0 && f.passes > 1 {
			next *= 2
		}
		if p.runsOut(ctx, f) {
			next = min(next, keepAlive)
		}
		f.dueAt = at.Add(next).Unix()
		f.health, f.trouble, f.since, f.repairs = "", "", 0, 0
		if err := p.mark(ctx, p.db, f); err != nil {
			return false, err
		}
		if f.show && (f.spare == 0 && f.seconds == 0 || now && len(f.parts) < 2) {
			if err := p.gauge(ctx, f, now); err != nil {
				p.log.Warn("could not look into a file", "release", f.title, "error", err)
			}
		}
		if was == broken {
			defer p.tellPages(f)
			return false, errors.Join(p.record(ctx, p.db, f, events.System, "recovered", ""), forgive(ctx, p.db, p.typeOf(ctx, f), f.hash, at))
		}
		return false, nil
	}
	if text := p.serviceTrouble(ctx, f); text != "" { // says nothing about this file
		f.dueAt = at.Add(p.Timing.For(timing.Round)).Unix()
		return false, errors.Join(p.mark(ctx, p.db, f), &remote.Outage{Message: text})
	}
	f.passes = 0
	switch {
	case f.bad():
		return false, p.mark(ctx, p.db, f)
	case f.health == suspect && f.since <= at.Add(-p.Timing.For(timing.Round)+time.Minute).Unix() || now:
		return true, p.mark(ctx, p.db, f)
	case f.health == "":
		f.health, f.since, f.trouble = suspect, at.Unix(), "It couldn't be read."
	}
	f.dueAt = f.since + int64(p.Timing.For(timing.Round)/time.Second)
	return false, p.mark(ctx, p.db, f)
}

// runsOut reports whether a file's service drops what isn't used for a while.
func (p *patrol) runsOut(ctx context.Context, f *linked) bool {
	all, _ := p.conn.Ready(ctx, adapter.Debrid)
	return slices.ContainsFunc(all, func(d integrations.Ready) bool {
		_, ok := d.Service.(adapter.Holder)
		return ok && d.ID == f.serviceID
	})
}

// typeOf is the type of the service a file is on, or "" if that service was removed.
func (p *patrol) typeOf(ctx context.Context, f *linked) string {
	all, _ := p.conn.Ready(ctx, adapter.Debrid)
	for _, d := range all {
		if d.ID == f.serviceID {
			return d.Type
		}
	}
	return ""
}

// confirm records a broken file, with a strike against its release if that's fair.
func (p *patrol) confirm(ctx context.Context, f *linked) error {
	at, typ := p.Now(), ""
	all, err := p.conn.Ready(ctx, adapter.Debrid)
	if err != nil {
		return err
	}
	why, struck, forever := "It can't be read any more.", true, false
	for _, d := range all {
		if d.ID != f.serviceID {
			continue
		}
		typ = d.Type
		h, ok := d.Service.(adapter.Holder)
		if !ok {
			break
		}
		theirs, err := p.theirs(ctx, f.hash)
		if err != nil {
			return err
		}
		has, err := h.Holds(ctx, theirs)
		if err != nil { // then nothing is certain yet
			return err
		}
		if has {
			break
		}
		// Every read counts as a download, so an item read lately didn't just run out.
		if at.Unix()-f.okAt < int64(torboxKeeps/time.Second) {
			why, forever = f.service+" no longer has it.", true
		} else {
			why, struck = f.service+" no longer keeps it, because it wasn't used for a while.", false
		}
	}
	if errors.Is(f.err, files.ErrFile) && !forever {
		why, typ = "It isn't a playable video.", everywhere
	}
	f.health, f.trouble, f.dueAt = broken, why, at.Unix()
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if struck && typ != "" {
		if err := p.strike(ctx, tx, typ, f.hash, f.title, why, forever, at); err != nil {
			return err
		}
	}
	// The rest of the same release is looked at next.
	for _, o := range p.all() {
		if o != f && o.hash == f.hash && o.serviceID == f.serviceID && o.health == "" {
			o.dueAt = 0
			if err := p.mark(ctx, tx, o); err != nil {
				return err
			}
		}
	}
	if f.spare > 0 { // a linked file waits for its replacement, but a broken backup is of no use
		if err := errors.Join(p.drop(ctx, tx, f.spare, f.id, f.season), p.record(ctx, tx, f, events.System, "backup_lost", f.title+" on "+f.service+". "+why)); err != nil {
			return err
		}
		defer p.tellPages(f)
		return tx.Commit()
	}
	if err := errors.Join(p.mark(ctx, tx, f), p.record(ctx, tx, f, events.System, "broken", f.title+". "+why)); err != nil {
		return err
	}
	defer p.tellPages(f)
	return tx.Commit()
}

// inspect does one round: look at what's due, then replace what's broken.
func (s *Service) inspect(ctx context.Context) error {
	if !s.round.TryLock() {
		jobs.Quiet(ctx)
		return nil
	}
	defer s.round.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 6*time.Minute)
	defer cancel()
	waiting, err := s.follow(ctx)
	if err != nil {
		return err
	}
	p, err := s.newPatrol(ctx)
	if err == nil && len(waiting) > 0 { // they may still turn up in their new mount
		late := func(f *linked) bool { return waiting[f.target] }
		p.list, p.spares = slices.DeleteFunc(p.list, late), slices.DeleteFunc(p.spares, late)
		p.trouble = fmt.Sprintf("%d files aren't in their service's new mount yet.", len(waiting))
	}
	if err != nil {
		return err
	}
	if !p.set.Check {
		jobs.Say(ctx, "Turned off")
		return nil
	}
	if len(p.list) == 0 {
		jobs.Say(ctx, "No files yet")
		return nil
	}
	defer s.hub.Publish(HealthTopic)
	var out *remote.Outage
	if err := p.open(ctx); errors.As(err, &out) {
		s.felt(out.Message)
		jobs.Trouble(ctx, out.Message, mountPage)
		return nil
	} else if err != nil {
		return err
	}
	now, everything := s.Now().Unix(), p.all()
	for _, f := range everything {
		if f.health == "" && p.gone(f) {
			f.health, f.since, f.trouble, f.dueAt = suspect, now, "It's no longer in the mount.", now+int64(s.Timing.For(timing.Round)/time.Second)
			if err := s.mark(ctx, s.db, f); err != nil {
				return err
			}
		}
	}
	var b brake
	if err := s.saved(ctx, "brake", &b); err != nil {
		return err
	}
	// After a pause, each file that failed is read once more before anything is decided.
	second := b.On && !b.Help && now >= s.again(&b)
	due, today, most := []*linked{}, 0, max(50, 2*len(everything)/min(p.set.Days, int(keepAlive/(24*time.Hour))))
	for _, f := range everything {
		if f.lookedAt > now-24*3600 && (f.passes > 0 || f.health != "") { // not those just found and read then
			today++
		}
		if ill := f.health == suspect || f.health == broken; ill && b.Look {
			due = append(due, f)
		} else if ill && second {
			if f.lookedAt < s.again(&b) {
				due = append(due, f)
			}
		} else if f.dueAt <= now {
			due = append(due, f)
		}
	}
	slices.SortStableFunc(due, func(a, b *linked) int {
		if x := strings.Compare(b.health, a.health); x != 0 && (a.health == "" || b.health == "") {
			return x // files in trouble first
		}
		return int(a.dueAt - b.dueAt)
	})
	// One file of each release goes before the second of any, because a release usually breaks as a whole.
	nth, seen := map[*linked]int{}, map[string]int{}
	for _, f := range due {
		if f.health == "" && f.dueAt >= 0 {
			key := f.serviceID + " " + f.hash
			seen[key]++
			nth[f] = seen[key]
		}
	}
	if n := slices.IndexFunc(due, func(f *linked) bool { return f.health == "" }); n >= 0 {
		slices.SortStableFunc(due[n:], func(a, b *linked) int { return nth[a] - nth[b] })
		room := most - today
		kept := due[:n:n]
		for _, f := range due[n:] {
			// Linked files that were never read since, and the rest of a broken release, don't wait for another day.
			if f.lookedAt > 0 && f.dueAt >= 0 || f.spare > 0 {
				if room--; room < 0 {
					continue
				}
			}
			kept = append(kept, f)
		}
		due = kept
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var sure, fresh []*linked
	var fail error
	trouble, start, looked := "", time.Now(), 0
	byService := map[string][]*linked{}
	for _, f := range due {
		byService[f.serviceID] = append(byService[f.serviceID], f)
	}
	for id, list := range byService { // one file at a time on each service
		wg.Go(func() {
			done := map[*linked]bool{}
			for len(list) > 0 {
				f := list[0]
				list = list[1:]
				was := f.health
				if done[f] || was == "" && time.Since(start) > readFor {
					continue
				}
				if ctx.Err() != nil {
					return
				}
				done[f] = true
				yes, err := p.look(ctx, f, b.Look && was == suspect)
				var rest []*linked
				if was == "" && f.health == suspect { // a release usually breaks as a whole, so the rest of it comes next
					for _, o := range everything {
						if o.serviceID == id && o.hash == f.hash && o.health == "" && !done[o] {
							o.dueAt = -1
							err = errors.Join(err, s.mark(ctx, s.db, o))
							rest = append(rest, o)
						}
					}
				}
				list = append(rest, list...)
				mu.Lock()
				looked++
				var out *remote.Outage
				if errors.As(err, &out) {
					trouble = out.Message
				} else if err != nil && ctx.Err() == nil {
					fail = errors.Join(fail, err)
				}
				if yes {
					sure = append(sure, f)
				} else if was == "" && f.health == suspect {
					fresh = append(fresh, f)
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if trouble == "" && p.trouble == "" {
		sure = append(sure, p.replaceable(ctx, fresh)...)
	}
	s.felt(cmp.Or(trouble, p.trouble))
	if fail != nil || ctx.Err() != nil {
		return fail
	}
	if err := p.saveStuck(ctx); err != nil {
		return err
	}
	if b.Look && trouble == "" && p.trouble == "" {
		if err := save(ctx, s.db, "brake", brake{From: b.From}); err != nil {
			return err
		}
	}
	stopped, err := p.braked(ctx, trouble)
	switch bad := len(sure) + len(fresh); { // the sure ones can count twice, if just found
	case err != nil:
		return err
	case stopped:
		n, err := p.standIn(ctx)
		text := "Repairs are paused, because too many files failed at once."
		if n > 0 {
			text += fmt.Sprintf(" %s switched to a backup.", plural(n, "title"))
		}
		jobs.Trouble(ctx, text, "/files")
		return err
	case trouble != "" || p.trouble != "":
		jobs.Trouble(ctx, cmp.Or(trouble, p.trouble), mountPage)
	case bad > 0:
		jobs.Trouble(ctx, plural(looked, "file")+" read, some with a problem.", "/files")
	case looked == 0:
		jobs.Say(ctx, nothingDue)
	default:
		jobs.Say(ctx, plural(looked, "file")+" read, all fine")
	}
	for _, f := range sure {
		if err := p.confirm(ctx, f); errors.As(err, &out) {
			s.felt(out.Message)
		} else if err != nil {
			return err
		}
	}
	return p.repair(ctx)
}

// replaceable picks the files that failed just now but needn't be read again later to be sure: others on the
// same service can be read, and a backup that plays is ready. When several releases fail at once, that's
// more likely an outage, so none are picked.
func (p *patrol) replaceable(ctx context.Context, fresh []*linked) (out []*linked) {
	groups := map[string][]*linked{}
	for _, f := range fresh {
		if f.spare == 0 {
			key := f.serviceID + " " + f.hash
			groups[key] = append(groups[key], f)
		}
	}
	if len(groups) > 2 {
		return nil
	}
	for _, list := range groups {
		f, ref := list[0], release.Ref{}
		if f.show {
			ref = f.refs[0]
		}
		if !p.othersRead(ctx, f) {
			continue
		}
		if b, err := p.takeOver(ctx, f.id, ref, f.hash); b != nil && err == nil {
			out = append(out, list...)
		}
	}
	return out
}

// othersRead reports whether another release on the same service can be read right now.
func (p *patrol) othersRead(ctx context.Context, f *linked) bool {
	seen := map[string]bool{f.hash: true}
	for _, o := range p.all() {
		if o.serviceID != f.serviceID || o.health != "" || seen[o.hash] || p.gone(o) {
			continue
		}
		if seen[o.hash] = true; files.Prove(ctx, o.target) == nil {
			return true
		}
		if len(seen) > 3 {
			break
		}
	}
	return false
}

// braked decides whether so much has failed that something bigger must be wrong.
// After a pause it decides once more, with every file read again.
func (p *patrol) braked(ctx context.Context, trouble string) (bool, error) {
	var b brake
	if err := p.saved(ctx, "brake", &b); err != nil {
		return false, err
	}
	now := p.Now().Unix()
	everything := p.all()
	count, ill, releases, unread := 0, 0, map[string]bool{}, false
	from := now - 3600
	if b.On {
		from = b.At - 3600
	}
	for _, f := range everything {
		if f.health != suspect && f.health != broken {
			continue
		}
		ill++
		if f.since > from && f.since > b.From {
			count++
			releases[f.hash] = true
			unread = unread || f.lookedAt < p.again(&b)
		}
	}
	switch {
	case b.On && (trouble != "" || p.trouble != ""): // some files couldn't be looked at
		return true, nil
	case b.On && ill == 0:
		b = brake{From: b.From}
		return false, errors.Join(save(ctx, p.db, "brake", b), events.Add(ctx, p.db, events.System, "health.recovered", "", ""))
	case b.On && (now < p.again(&b) || unread):
		return true, nil
	case b.On && p.many(count, len(releases), len(everything)):
		if b.Help {
			return true, nil
		}
		b.Help, b.Text = true, fmt.Sprintf("%s still can't be read.", plural(count, "file"))
		return true, errors.Join(save(ctx, p.db, "brake", b), events.Add(ctx, p.db, events.System, "health.help", "", b.Text+p.advice()))
	case b.On && count == 0: // those that are left failed long before
		return false, errors.Join(save(ctx, p.db, "brake", brake{From: b.From}), events.Add(ctx, p.db, events.System, "health.recovered", "", ""))
	case b.On: // the rest is to blame after all
		return false, errors.Join(save(ctx, p.db, "brake", brake{From: now}), events.Add(ctx, p.db, events.System, "health.continued", "", fmt.Sprintf("%s still can't be read and will be replaced.", plural(count, "file"))))
	case p.many(count, len(releases), len(everything)):
		b = brake{On: true, At: now, From: b.From, Text: fmt.Sprintf("%d of %d files failed within an hour.", count, len(everything))}
		return true, errors.Join(save(ctx, p.db, "brake", b), events.Add(ctx, p.db, events.System, "health.paused", "", b.Text))
	}
	return false, nil
}

// Resume lets repairs go on after a person has had a look.
func (s *Service) Resume(ctx context.Context, actor string) error {
	defer s.hub.Publish(HealthTopic)
	if err := errors.Join(save(ctx, s.db, "brake", brake{From: s.Now().Unix(), Look: true}), events.Add(ctx, s.db, actor, "health.resumed", "", "")); err != nil {
		return err
	}
	return s.queue.Add(ctx, jobs.Job{Type: jobHealth, Key: jobHealth, Priority: 10})
}

// repair queues searches for replacements, less and less often for files that can't be replaced.
func (p *patrol) repair(ctx context.Context) error {
	now := p.Now()
	queued := map[string]bool{}
	for _, f := range p.list {
		if !f.bad() || f.dueAt > now.Unix() {
			continue
		}
		f.dueAt = now.Add(24 * time.Hour).Unix()
		if p.set.Repair || f.health == wrong {
			f.dueAt = now.Add(time.Hour << min(f.repairs, 5)).Unix()
			f.repairs++
			key := fmt.Sprint(f.id, " ", f.season)
			if !queued[key] {
				queued[key] = true
				var err error
				if f.show {
					err = p.enqueueShow(ctx, showRequest{ID: f.id, Season: f.season, Repair: true}, 10)
				} else {
					err = p.enqueue(ctx, request{ID: f.id, Repair: true}, 10)
				}
				if err != nil {
					return err
				}
			}
		}
		if err := p.mark(ctx, p.db, f); err != nil {
			return err
		}
	}
	return nil
}

// Fix is for a person who found something wrong with a movie, or an episode of a show.
// A file that won't play is checked and replaced only if that's true; a wrong one is replaced anyway.
func (s *Service) Fix(ctx context.Context, actor, id string, season, number int, isWrong bool) error {
	list, err := s.linkedFiles(ctx)
	if err != nil {
		return err
	}
	if s.pick(list, id, season, number) == nil {
		return &Stop{"There's no file to fix yet."}
	}
	how := "check"
	if isWrong {
		how = wrong
	}
	if number > 0 {
		s.seasonNote(ctx, id, season, number, "Checking the file.")
		return s.enqueueShow(ctx, showRequest{ID: id, Season: season, Episode: number, Actor: actor, Fix: how}, 20)
	}
	s.note(ctx, id, "Checking the file.")
	return s.enqueue(ctx, request{ID: id, Actor: actor, Manual: true, Fix: how}, 20)
}

func (s *Service) pick(list []*linked, id string, season, number int) *linked {
	for _, f := range list {
		if f.id == id && (!f.show || slices.Contains(f.refs, release.Ref{Season: season, Number: number})) {
			return f
		}
	}
	return nil
}

// examine does the first half of a fix. It returns a Stop if the file turns out to be fine.
func (s *Service) examine(ctx context.Context, actor, id string, season, number int, how string) error {
	p, err := s.newPatrol(ctx)
	if err != nil {
		return err
	}
	f := s.pick(p.list, id, season, number)
	if f == nil {
		return &Stop{"There's no file to fix any more."}
	}
	defer s.recounted(ctx, id)
	if how == wrong {
		now := s.Now()
		f.health, f.trouble, f.since, f.dueAt, f.repairs = wrong, actor+" reported it as wrong.", now.Unix(), now.Add(time.Hour).Unix(), 0
		return errors.Join(denounce(ctx, s.db, f, actor, now), s.forget(ctx, f), s.mark(ctx, s.db, f), s.record(ctx, s.db, f, actor, "reported", f.title))
	}
	if err := p.open(ctx); err != nil {
		return err
	}
	if !slices.Contains(p.list, f) {
		return &remote.Outage{Message: p.trouble}
	}
	sure, err := p.look(ctx, f, true)
	switch {
	case err != nil:
		return err
	case f.err == nil:
		return &Stop{s.found(ctx, f)}
	case sure:
		if err := p.confirm(ctx, f); err != nil {
			return err
		}
	}
	f.dueAt = s.Now().Add(time.Hour).Unix() // this search is the first attempt
	return s.mark(ctx, s.db, f)
}

// found says what checking a file that can be read led to.
func (s *Service) found(ctx context.Context, f *linked) string {
	if f.show {
		var parts, doubt string
		var list []piece
		err := s.db.QueryRowContext(ctx, "SELECT parts,doubt FROM episode_copies WHERE show_id=? AND season=? AND number=? AND current=1", f.id, f.season, f.refs[0].Number).Scan(&parts, &doubt)
		if err == nil && parts != "" {
			err = json.Unmarshal([]byte(parts), &list)
		}
		switch {
		case err != nil:
			s.log.Error("could not read what a check changed", "error", err)
		case len(list) > max(1, len(f.parts)):
			return fmt.Sprintf("The file can be read, but it was only part of the episode. The release has the rest, so the episode now has all %d parts.", len(list))
		case doubt != "":
			return "The file can be read and stays, but it may not be the right one. " + doubt
		}
	}
	return "Every part of the file that was tried can be read, so nothing changed. If it's the wrong video or a bad copy, choose that under Fix."
}

// forget removes the backups that are the same release as a file reported as wrong.
func (s *Service) forget(ctx context.Context, f *linked) error {
	number := 0
	if f.show {
		number = f.refs[0].Number
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM backups WHERE title_id=? AND season=? AND number>=? AND number<=? AND hash=?", f.id, f.season, number, number+max(len(f.refs)-1, 0), f.hash)
	return err
}

type pulse struct {
	at      int64
	trouble string
}

func (s *Service) felt(trouble string) {
	s.mu.Lock()
	s.beat = pulse{s.Now().Unix(), trouble}
	s.mu.Unlock()
}

// Problem is a broken file, for the health page.
type Problem struct {
	Show    bool   `json:"show"`
	ID      string `json:"id"`
	Title   string `json:"title"`
	Part    string `json:"part"`
	Release string `json:"release"`
	Text    string `json:"text"`
	State   string `json:"state"`
	Since   int64  `json:"since"`
}

type Health struct {
	Settings HealthSettings `json:"settings"`
	Total    int            `json:"total"`
	Read     int            `json:"read"` // within the days of one full pass
	At       int64          `json:"at"`   // of the latest round since the start
	Trouble  string         `json:"trouble"`
	Paused   bool           `json:"paused"`
	PausedAt int64          `json:"pausedAt"`
	Reason   string         `json:"reason"`
	Again    int64          `json:"again"`    // when the failed files are read once more, or 0 if a person has to decide
	Every    int            `json:"every"`    // minutes between rounds
	Switched int            `json:"switched"` // to a backup during this pause
	Stuck    []Stuck        `json:"stuck"`    // mounts that a restart may help
	Problems []Problem      `json:"problems"`
	Doubts   []Doubt        `json:"doubts"` // files that play, but may not be what they should be
	Avoided  []Avoided      `json:"-"`      // they have a page of their own
	Backups  *Cover         `json:"backups"`
	Upgrades *Upgrades      `json:"upgrades"`
}

type Doubt struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Part  string `json:"part"`
	Text  string `json:"text"`
}

func (s *Service) doubts(ctx context.Context) ([]Doubt, error) {
	out := []Doubt{}
	rows, err := s.db.QueryContext(ctx, `SELECT c.show_id,x.title,c.season,MIN(c.number),MAX(c.number),c.doubt FROM episode_copies c JOIN shows x ON x.id=c.show_id
		WHERE c.current=1 AND c.doubt<>'' AND c.health='' GROUP BY c.show_id,c.target ORDER BY x.title COLLATE NOCASE,c.season,c.number`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d Doubt
		var season, from, to int
		if err := rows.Scan(&d.ID, &d.Title, &season, &from, &to, &d.Text); err != nil {
			return nil, err
		}
		list := []int{from}
		if to > from {
			list = append(list, to)
		}
		d.Part = naming.Code(season, list)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Service) Health(ctx context.Context) (*Health, error) {
	h := &Health{Problems: []Problem{}, Doubts: []Doubt{}}
	var b brake
	var err error
	if h.Settings, err = s.healthSettings(ctx); err != nil {
		return nil, err
	}
	if err := s.saved(ctx, "brake", &b); err != nil {
		return nil, err
	}
	h.Paused, h.PausedAt, h.Reason, h.Every, h.Switched = b.On, b.At, b.Text, s.Timing.Number(timing.Round), b.In
	if b.On && !b.Help {
		h.Again = s.again(&b)
	}
	if h.Avoided, err = s.Avoided(ctx); err != nil {
		return nil, err
	}
	list, err := s.linkedFiles(ctx)
	if err != nil {
		return nil, err
	}
	if h.Backups, err = s.cover(ctx, h.Settings.Backups); err != nil {
		return nil, err
	}
	if h.Upgrades, err = s.upgradeState(ctx, h.Settings.Upgrades == "on"); err != nil {
		return nil, err
	}
	if h.Doubts, err = s.doubts(ctx); err != nil {
		return nil, err
	}
	if h.Stuck, err = s.stuck(ctx, list); err != nil {
		return nil, err
	}
	h.Total = len(list)
	since := s.Now().AddDate(0, 0, -h.Settings.Days).Unix()
	for _, f := range list {
		if f.okAt >= since {
			h.Read++
		}
		if f.health != "" {
			h.Problems = append(h.Problems, Problem{f.show, f.id, f.name, f.label(), f.title, f.trouble, f.health, f.since})
		}
	}
	s.mu.Lock()
	h.At, h.Trouble = s.beat.at, s.beat.trouble
	s.mu.Unlock()
	return h, nil
}
