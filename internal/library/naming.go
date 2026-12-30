package library

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"cachearr/internal/adapter"
	"cachearr/internal/events"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/naming"
	"cachearr/internal/release"
)

const (
	jobRename   = "library.rename"
	NamingTopic = "naming"
)

// chosen are the naming profiles in use.
type chosen struct {
	Movies string `json:"movies"`
	Shows  string `json:"shows"`
}

func (c *chosen) of(kind string) *string {
	if kind == naming.Shows {
		return &c.Shows
	}
	return &c.Movies
}

func (s *Service) chosen(ctx context.Context) (chosen, error) {
	c := chosen{naming.Usual, naming.Usual}
	return c, s.saved(ctx, "naming", &c)
}

func namings(ctx context.Context, q querier, kind string) ([]naming.Profile, error) {
	list := naming.BuiltIn(kind)
	rows, err := q.QueryContext(ctx, "SELECT id,data FROM namings WHERE kind=? ORDER BY created_at,id", kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, data string
		var p naming.Profile
		if err := rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &p); err != nil {
			return nil, err
		}
		p.ID, p.Kind, p.BuiltIn = id, kind, false
		list = append(list, p)
	}
	return list, rows.Err()
}

// naming is the profile in use for movies or shows.
func (s *Service) naming(ctx context.Context, kind string) (naming.Profile, error) {
	c, err := s.chosen(ctx)
	if err != nil {
		return naming.Profile{}, err
	}
	list, err := namings(ctx, s.db, kind)
	if err != nil {
		return naming.Profile{}, err
	}
	n := slices.IndexFunc(list, func(p naming.Profile) bool { return p.ID == *c.of(kind) })
	return list[max(n, 0)], nil
}

func aKind(kind string) error {
	if kind != naming.Movies && kind != naming.Shows {
		return ErrNotFound
	}
	return nil
}

var errNoNaming = &Stop{"That naming profile no longer exists."}

// SaveNaming changes a naming profile of someone's own, or makes a new one when its ID is empty.
func (s *Service) SaveNaming(ctx context.Context, actor string, p naming.Profile) (*naming.Profile, error) {
	if err := aKind(p.Kind); err != nil {
		return nil, err
	}
	p.Name, p.BuiltIn, p.Description = strings.TrimSpace(p.Name), false, strings.TrimSpace(p.Description)
	p.Folder, p.Season, p.File = strings.TrimSpace(p.Folder), strings.TrimSpace(p.Season), strings.TrimSpace(p.File)
	if p.Kind == naming.Movies {
		p.Season = ""
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	list, err := namings(ctx, tx, p.Kind)
	if err != nil {
		return nil, err
	}
	bad := integrations.FieldErrors(p.Problems())
	switch {
	case p.Name == "" || len(p.Name) > 40:
		bad["name"] = "Enter a name of up to 40 characters."
	case slices.ContainsFunc(list, func(o naming.Profile) bool { return o.ID != p.ID && strings.EqualFold(o.Name, p.Name) }):
		bad["name"] = "Another profile has this name."
	}
	if len(p.Description) > 200 {
		bad["description"] = "Use up to 200 characters."
	}
	if len(bad) > 0 {
		return nil, bad
	}
	action := "naming.changed"
	if p.ID == "" {
		if len(list) >= maxProfiles {
			return nil, &Stop{fmt.Sprintf("There can be at most %d profiles.", maxProfiles)}
		}
		p.ID, action = rand.Text(), "naming.added"
	} else if !slices.ContainsFunc(list, func(o naming.Profile) bool { return o.ID == p.ID && !o.BuiltIn }) {
		return nil, errNoNaming
	}
	b, _ := json.Marshal(p)
	if _, err := tx.ExecContext(ctx, "INSERT INTO namings VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data", p.ID, p.Kind, string(b), s.Now().Unix()); err != nil {
		return nil, err
	}
	if err := events.Add(ctx, tx, actor, action, p.Name, ""); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.hub.Publish(NamingTopic)
	return &p, nil
}

// DeleteNaming removes one of someone's own. If it's in use, the usual one takes its place.
func (s *Service) DeleteNaming(ctx context.Context, actor, kind, id string) error {
	if err := aKind(kind); err != nil {
		return err
	}
	list, err := namings(ctx, s.db, kind)
	if err != nil {
		return err
	}
	n := slices.IndexFunc(list, func(p naming.Profile) bool { return p.ID == id && !p.BuiltIn })
	if n < 0 {
		return errNoNaming
	}
	c, err := s.chosen(ctx)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM namings WHERE id=?", id); err != nil {
		return err
	}
	if *c.of(kind) == id {
		*c.of(kind) = naming.Usual
		if err := save(ctx, tx, "naming", c); err != nil {
			return err
		}
	}
	if err := events.Add(ctx, tx, actor, "naming.removed", list[n].Name, ""); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.hub.Publish(NamingTopic)
	return nil
}

// UseNaming chooses the profile for new names. Files that are there keep theirs until someone asks.
func (s *Service) UseNaming(ctx context.Context, actor, kind, id string) error {
	if err := aKind(kind); err != nil {
		return err
	}
	list, err := namings(ctx, s.db, kind)
	if err != nil {
		return err
	}
	n := slices.IndexFunc(list, func(p naming.Profile) bool { return p.ID == id })
	if n < 0 {
		return errNoNaming
	}
	c, err := s.chosen(ctx)
	if err != nil || *c.of(kind) == id {
		return err
	}
	*c.of(kind) = id
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := save(ctx, tx, "naming", c); err != nil {
		return err
	}
	if err := events.Add(ctx, tx, actor, "naming.chosen", list[n].Name, kind); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.hub.Publish(NamingTopic)
	return nil
}

// nameSet is the folder of a title and the path of each of its links. A link is known by its file's
// first episode, so names can be given back after they changed.
type nameSet struct {
	Folder string            `json:"folder"`
	Links  map[string]string `json:"links"`
}

// titled is a movie or show with what its names are made of.
type titled struct {
	kind, id, title string
	folder          string
	facts           naming.Facts
	files           []*namedFile
}

type namedFile struct {
	key   string // as in S01E01, or "movie"
	link  string
	facts naming.Facts
	refs  []release.Ref
}

func stem(path string) string { return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) }

func movieFacts(m *adapter.Movie) naming.Facts {
	f := naming.Facts{Title: m.Title, Original: m.Original, Year: m.Year, TMDB: m.TMDB, IMDB: m.IMDB, Rating: m.Rating}
	if m.Collection != nil {
		f.Collection = m.Collection.Name
	}
	return f
}

func (f *fileFacts) into(x naming.Facts) naming.Facts {
	x.Release, x.File, x.Service = f.title, stem(f.target), f.service
	if x.Part = 0; f.split {
		x.Part = 1
	}
	return x
}

// fileFacts is where a name's quality comes from.
type fileFacts struct {
	title, target, service string
	split                  bool // there are more files
}

func (c *Copy) facts() *fileFacts {
	if c == nil {
		return &fileFacts{}
	}
	return &fileFacts{c.Title, c.target, c.Service, len(c.parts) > 1}
}

func showFacts(x *adapter.Show) naming.Facts {
	return naming.Facts{Title: x.Title, Original: x.Original, Year: x.Year, TMDB: x.TMDB, TVDB: x.TVDB, IMDB: x.IMDB, Rating: x.Rating}
}

// episodeFacts describes a file with one or more episodes. Before counts the episodes of earlier seasons.
func episodeFacts(x *adapter.Show, es []*Episode, before int) naming.Facts {
	f := showFacts(x)
	f.Season, f.Aired = es[0].Season, es[0].Aired
	for _, e := range es {
		f.Episodes = append(f.Episodes, e.Number)
		if e.Season > 0 {
			f.Absolute = append(f.Absolute, before+e.Number)
		}
	}
	if t := es[0].Title; !plainTitle.MatchString(t) {
		f.EpisodeTitle = t
	}
	return f
}

func earlier(list []*Season, number int) (n int) {
	for _, x := range list {
		if x.Number > 0 && x.Number < number {
			n += len(x.Episodes)
		}
	}
	return
}

func (s *Service) titledMovie(ctx context.Context, m *Movie) (*titled, error) {
	t := &titled{kind: naming.Movies, id: m.ID, title: m.Info.Title, folder: m.folder, facts: movieFacts(&m.Info)}
	if m.link == "" {
		return t, nil
	}
	c, err := s.current(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	t.files = []*namedFile{{key: "movie", link: m.link, facts: c.facts().into(t.facts)}}
	return t, nil
}

func (s *Service) titledShow(ctx context.Context, x *Show) (*titled, error) {
	t := &titled{kind: naming.Shows, id: x.ID, title: x.Info.Title, folder: x.folder, facts: showFacts(&x.Info)}
	list, err := s.episodes(ctx, x.ID)
	if err != nil {
		return nil, err
	}
	for _, season := range list {
		var order []string
		by := map[string][]*Episode{}
		for _, e := range season.Episodes {
			if e.link == "" {
				continue
			}
			if by[e.link] == nil {
				order = append(order, e.link)
			}
			by[e.link] = append(by[e.link], e)
		}
		for _, link := range order {
			es := by[link]
			n := &namedFile{key: naming.Code(es[0].Season, []int{es[0].Number}), link: link, facts: es[0].Copy.facts().into(episodeFacts(&x.Info, es, earlier(list, season.Number)))}
			for _, e := range es {
				n.refs = append(n.refs, e.ref())
			}
			t.files = append(t.files, n)
		}
	}
	return t, nil
}

func (s *Service) titled(ctx context.Context, kind, id string) (*titled, error) {
	if kind == naming.Movies {
		m, err := s.get(ctx, id)
		if err != nil {
			return nil, err
		}
		return s.titledMovie(ctx, m)
	}
	x, err := s.show(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.titledShow(ctx, x)
}

func (t *titled) now() nameSet {
	n := nameSet{t.folder, map[string]string{}}
	for _, f := range t.files {
		n.Links[f.key] = f.link
	}
	return n
}

// wants gives the names a profile would. Two files never get the same one.
func (t *titled) wants(p naming.Profile) nameSet {
	if t.folder == "" {
		return t.now()
	}
	out := nameSet{filepath.Join(filepath.Dir(t.folder), p.FolderName(t.facts)), map[string]string{}}
	used := map[string]bool{}
	for _, f := range t.files {
		dir := out.Folder
		if t.kind == naming.Shows {
			dir = filepath.Join(dir, p.SeasonName(f.facts))
		}
		name, ext := p.FileName(f.facts), strings.ToLower(filepath.Ext(f.link))
		if used[filepath.Join(dir, name)] {
			name = coded(name, f.facts)
		}
		used[filepath.Join(dir, name)] = true
		out.Links[f.key] = filepath.Join(dir, name+ext)
	}
	return out
}

// coded adds the episode's number to a name that another file has already.
func coded(name string, f naming.Facts) string {
	end := ""
	if at := strings.LastIndex(name, " - pt"); f.Part > 0 && at > 0 {
		name, end = name[:at], name[at:]
	}
	return name + " - " + naming.Code(f.Season, f.Episodes) + end
}

// Rename is one name before and after, relative to the library folder.
type Rename struct {
	Old string `json:"old"`
	New string `json:"new"`
}

// Renames is what would change for one title.
type Renames struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	Year   int      `json:"year"`
	Folder *Rename  `json:"folder"` // nil if it stays
	Files  []Rename `json:"files"`
}

func (t *titled) changes(to nameSet) *Renames {
	r := &Renames{ID: t.id, Title: t.title, Year: t.facts.Year, Files: []Rename{}}
	if t.folder == "" {
		return nil
	}
	if to.Folder != t.folder {
		r.Folder = &Rename{filepath.Base(t.folder), filepath.Base(to.Folder)}
	}
	for _, f := range t.files {
		old, _ := filepath.Rel(t.folder, f.link)
		if new, _ := filepath.Rel(to.Folder, cmp.Or(to.Links[f.key], f.link)); to.Links[f.key] != "" && new != old {
			r.Files = append(r.Files, Rename{old, new})
		}
	}
	if r.Folder == nil && len(r.Files) == 0 {
		return nil
	}
	return r
}

// Renames lists every title whose names differ from what the profile in use gives.
func (s *Service) Renames(ctx context.Context, kind string) ([]*Renames, error) {
	if err := aKind(kind); err != nil {
		return nil, err
	}
	p, err := s.naming(ctx, kind)
	if err != nil {
		return nil, err
	}
	out := []*Renames{}
	add := func(t *titled, err error) error {
		if err == nil {
			if r := t.changes(t.wants(p)); r != nil {
				out = append(out, r)
			}
		}
		return err
	}
	if kind == naming.Movies {
		list, err := s.list(ctx, "WHERE folder<>'' ORDER BY title")
		if err != nil {
			return nil, err
		}
		for _, m := range list {
			if err := add(s.titledMovie(ctx, m)); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+showColumns+" FROM shows WHERE folder<>'' ORDER BY title")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []*Show
	for rows.Next() {
		x, err := scanShow(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for _, x := range list {
		if err := add(s.titledShow(ctx, x)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// RenameState is how the latest renaming went, or is going.
type RenameState struct {
	Batch   string       `json:"batch"`
	Running bool         `json:"running"`
	Undoing bool         `json:"undoing"`
	At      int64        `json:"at"`
	Total   int          `json:"total"`
	Done    int          `json:"done"`
	Files   int          `json:"files"`
	Now     string       `json:"now"`
	Failed  []RenameNote `json:"failed"`
	Waiting []RenameNote `json:"waiting"` // held up, by someone watching
	Undo    bool         `json:"undo"`    // it can be taken back
}

type RenameNote struct {
	Title string `json:"title"`
	Note  string `json:"note"`
}

type NamingKind struct {
	Profiles []naming.Profile `json:"profiles"`
	Now      string           `json:"now"`
	Folders  int              `json:"folders"` // that have other names than the profile gives
	Files    int              `json:"files"`
	Last     *RenameState     `json:"last"`
}

type Naming struct {
	Movies *NamingKind   `json:"movies"`
	Shows  *NamingKind   `json:"shows"`
	Parts  []naming.Part `json:"parts"`
}

func (s *Service) Naming(ctx context.Context) (*Naming, error) {
	c, err := s.chosen(ctx)
	if err != nil {
		return nil, err
	}
	out := &Naming{Movies: &NamingKind{}, Shows: &NamingKind{}, Parts: naming.Parts}
	for kind, k := range map[string]*NamingKind{naming.Movies: out.Movies, naming.Shows: out.Shows} {
		if k.Profiles, err = namings(ctx, s.db, kind); err != nil {
			return nil, err
		}
		if k.Now = *c.of(kind); !slices.ContainsFunc(k.Profiles, func(p naming.Profile) bool { return p.ID == k.Now }) {
			k.Now = naming.Usual
		}
		if k.Last, err = s.lastRename(ctx, kind); err != nil {
			return nil, err
		}
		if k.Last != nil && k.Last.Running { // the comparison means nothing until it's done
			continue
		}
		list, err := s.Renames(ctx, kind)
		if err != nil {
			return nil, err
		}
		for _, r := range list {
			if r.Folder != nil {
				k.Folders++
			}
			k.Files += len(r.Files)
		}
	}
	return out, nil
}

func (s *Service) lastRename(ctx context.Context, kind string) (*RenameState, error) {
	r := &RenameState{Failed: []RenameNote{}, Waiting: []RenameNote{}}
	err := s.db.QueryRowContext(ctx, "SELECT batch FROM renames WHERE kind=? ORDER BY id DESC LIMIT 1", kind).Scan(&r.Batch)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT title,state,note,wanted<>'',files,at FROM renames WHERE batch=? ORDER BY id", r.Batch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var title, state, note string
		var undoing bool
		var files int
		var at int64
		if err := rows.Scan(&title, &state, &note, &undoing, &files, &at); err != nil {
			return nil, err
		}
		r.Total, r.At, r.Undoing = r.Total+1, max(r.At, at), r.Undoing || undoing
		switch state {
		case "done":
			r.Done, r.Files = r.Done+1, r.Files+files
		case "failed":
			r.Failed = append(r.Failed, RenameNote{title, note})
		case "waiting":
			r.Running = true
			if note != "" {
				r.Waiting = append(r.Waiting, RenameNote{title, note})
			} else if r.Now == "" {
				r.Now = title
			}
		}
	}
	r.Undo = !r.Running && !r.Undoing && r.Done > 0
	return r, rows.Err()
}

// StartRename queues every title that needs it.
func (s *Service) StartRename(ctx context.Context, actor, kind string) error {
	list, err := s.Renames(ctx, kind)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return &Stop{"Everything already has the right name."}
	}
	return s.queueRenames(ctx, actor, kind, "library.renaming", func(tx *sql.Tx, batch string) error {
		for _, r := range list {
			if _, err := tx.ExecContext(ctx, "INSERT INTO renames(batch,kind,title_id,title,state,at) VALUES(?,?,?,?,'waiting',?)", batch, kind, r.ID, r.Title, s.Now().Unix()); err != nil {
				return err
			}
		}
		return nil
	})
}

// UndoRename gives everything from the latest renaming its old names back.
func (s *Service) UndoRename(ctx context.Context, actor, kind string) error {
	last, err := s.lastRename(ctx, kind)
	if err != nil {
		return err
	}
	if last == nil || !last.Undo {
		return &Stop{"There's nothing to undo."}
	}
	return s.queueRenames(ctx, actor, kind, "library.unrenaming", func(tx *sql.Tx, batch string) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO renames(batch,kind,title_id,title,state,wanted,at) SELECT ?,kind,title_id,title,'waiting',before,? FROM renames WHERE batch=? AND state='done' ORDER BY id", batch, s.Now().Unix(), last.Batch)
		return err
	})
}

func (s *Service) queueRenames(ctx context.Context, actor, kind, action string, fill func(*sql.Tx, string) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var busy bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM renames WHERE kind=? AND state='waiting')", kind).Scan(&busy); err != nil {
		return err
	}
	if busy {
		return &Stop{"Files are being renamed already. Wait until that's done."}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM renames WHERE at<?", s.Now().AddDate(0, 0, -90).Unix()); err != nil {
		return err
	}
	if err := fill(tx, rand.Text()); err != nil {
		return err
	}
	if err := events.Add(ctx, tx, actor, action, kind, ""); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.hub.Publish(NamingTopic)
	return s.queue.Add(ctx, jobs.Job{Type: jobRename, Key: jobRename, Priority: 15})
}

// renameWaiting works through what's queued. Titles being watched wait for the next round.
func (s *Service) renameWaiting(ctx context.Context) error {
	s.renaming.Lock() // a second round would record the new names as the old ones
	defer s.renaming.Unlock()
	type row struct {
		id                         int64
		batch, kind, title, wanted string
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,batch,kind,title_id,wanted FROM renames WHERE state='waiting' ORDER BY id")
	if err != nil {
		return err
	}
	defer rows.Close()
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.batch, &r.kind, &r.title, &r.wanted); err != nil {
			return err
		}
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	moved := map[string]string{} // by kind, a folder that's gone, so media servers notice
	went := map[string]int{}
	for _, r := range list {
		var before *nameSet
		var n int
		var err error
		if r.kind == bySwitch {
			n, err = s.switchShow(ctx, r.batch, r.title, r.wanted)
		} else {
			before, n, err = s.renameTitle(ctx, r.kind, r.title, r.wanted, moved)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		state, note := "done", ""
		var wait *later
		switch {
		case errors.As(err, &wait):
			state, note = "waiting", wait.why
		case errors.Is(err, ErrNotFound): // removed since
			state = "undone"
		case errors.Is(err, errPlaying):
			state, note = "waiting", "Someone is watching it. Cachearr tries again every few minutes."
		case err != nil:
			state, note = "failed", err.Error()
			var stop *Stop
			if !errors.As(err, &stop) {
				s.log.Error("could not rename a title", "error", err)
				note = "Something went wrong."
			}
		}
		old := ""
		if before != nil {
			b, _ := json.Marshal(before)
			old = string(b)
		}
		if _, err := s.db.ExecContext(ctx, "UPDATE renames SET state=?,note=?,before=?,files=?,at=? WHERE id=?", state, note, old, n, s.Now().Unix(), r.id); err != nil {
			return err
		}
		went[state]++
		s.hub.Publish(NamingTopic)
		if r.kind == bySwitch {
			s.hub.Publish(OrderTopic)
		}
	}
	switch {
	case went["failed"] > 0:
		jobs.Trouble(ctx, plural(went["failed"], "title")+" couldn't be renamed.", "/settings/naming")
	case went["waiting"] > 0:
		jobs.Say(ctx, plural(went["waiting"], "title")+" still waiting")
	case went["done"] > 0:
		jobs.Say(ctx, plural(went["done"], "title")+" renamed")
	default:
		jobs.Say(ctx, "Nothing was waiting")
	}
	for kind, folder := range moved {
		s.log.Info("asking media servers to look at everything, because folders were renamed", "kind", kind)
		s.tell(ctx, "", folder)
	}
	return nil
}

// renameTitle gives one title its new names and returns the old ones. What worked is kept, even if
// something else didn't.
func (s *Service) renameTitle(ctx context.Context, kind, id, wanted string, moved map[string]string) (*nameSet, int, error) {
	ctx, release, err := s.claim(ctx, id, false)
	if err != nil {
		return nil, 0, err
	}
	defer release()
	s.moving.Lock() // links aren't pointed at another mount meanwhile
	defer s.moving.Unlock()
	t, err := s.titled(ctx, kind, id)
	if err != nil {
		return nil, 0, err
	}
	before := t.now()
	var to nameSet
	if wanted != "" {
		if err := json.Unmarshal([]byte(wanted), &to); err != nil {
			return nil, 0, err
		}
	} else {
		p, err := s.naming(ctx, kind)
		if err != nil {
			return nil, 0, err
		}
		to = t.wants(p)
	}
	if t.changes(to) == nil {
		return &before, 0, nil
	}
	if on, _ := s.nowPlaying(ctx); s.isPlaying(ctx, t, on) {
		return nil, 0, errPlaying
	}
	if taken, err := s.folderTaken(ctx, t, to.Folder); err != nil {
		return nil, 0, err
	} else if taken {
		return nil, 0, &Stop{"Another title already uses the folder " + filepath.Base(to.Folder) + ". Add {tmdb-{TmdbId}} to the folder's pattern."}
	}
	n, failed := t.move(to)
	if err := s.keepNames(context.WithoutCancel(ctx), t, before); err != nil {
		return nil, n, err
	}
	if t.folder != before.Folder {
		moved[kind] = before.Folder
	} else if n > 0 {
		s.tell(ctx, id, t.folder)
	}
	s.hub.Publish(map[string]string{naming.Movies: Topic, naming.Shows: ShowTopic}[kind])
	return &before, n, failed
}

func (s *Service) isPlaying(ctx context.Context, t *titled, on []adapter.Playing) bool {
	if t.kind == naming.Movies {
		m, err := s.get(ctx, t.id)
		return err == nil && moviePlaying(on, m)
	}
	for _, f := range t.files {
		for _, r := range f.refs {
			if slices.ContainsFunc(on, func(p adapter.Playing) bool {
				return episodePlaying([]adapter.Playing{p}, r) && (p.Title == "" || bare(p.Title) == bare(t.title))
			}) {
				return true
			}
		}
	}
	return false
}

// taken reports whether another title has this folder on record.
func (s *Service) folderTaken(ctx context.Context, t *titled, folder string) (used bool, _ error) {
	return used, s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM movies WHERE folder=?1 AND id<>?2 UNION ALL SELECT 1 FROM shows WHERE folder=?1 AND id<>?2)", folder, t.id).Scan(&used)
}

func there(path string) bool { _, err := os.Lstat(path); return err == nil }

// move renames on disk, and notes in t where everything is afterwards. Going through it again after
// an interruption does no harm: what already moved is recognized.
func (t *titled) move(to nameSet) (n int, failed error) {
	if _, err := os.Stat(filepath.Dir(t.folder)); err != nil {
		return 0, &Stop{"The library folder can't be reached."}
	}
	if to.Folder != t.folder {
		old, new := there(t.folder), there(to.Folder)
		switch {
		case old && new:
			return 0, &Stop{"There's already a folder called " + filepath.Base(to.Folder) + "."}
		case old:
			if err := os.Rename(t.folder, to.Folder); err != nil {
				return 0, &Stop{"The folder couldn't be renamed: " + reason(err)}
			}
		}
		for _, f := range t.files {
			if rel, ok := strings.CutPrefix(f.link, t.folder+"/"); ok {
				f.link = filepath.Join(to.Folder, rel)
			}
		}
		t.folder = to.Folder
	}
	left := map[string]bool{}
	for _, f := range t.sorted(to) {
		path := to.Links[f.key]
		if path == "" || path == f.link {
			continue
		}
		old, new := there(f.link), there(path)
		if old && new {
			failed = &Stop{"There's already a file called " + filepath.Base(path) + "."}
			continue
		}
		if old {
			others := otherParts(f.link)
			err := os.MkdirAll(filepath.Dir(path), 0o775)
			if err == nil {
				err = os.Rename(f.link, path)
			}
			for n, p := range others {
				if to := partLink(path, n, p); err == nil && to != path && !there(to) {
					err = os.Rename(p, to)
				}
				follow(p, partLink(path, n, p))
			}
			if err != nil {
				failed = &Stop{filepath.Base(f.link) + " couldn't be renamed: " + reason(err)}
				continue
			}
		}
		follow(f.link, path)
		left[filepath.Dir(f.link)] = true
		f.link = path
		n++
	}
	for dir := range left {
		if dir != t.folder {
			os.Remove(dir) // only succeeds if it's empty
		}
	}
	return n, failed
}

// sorted puts files in an order in which each new name is free by the time it's given: when numbers move up
// by one, the last goes first. Of two that trade names, one gets another name for a moment.
func (t *titled) sorted(to nameSet) (out []*namedFile) {
	left := slices.Clone(t.files)
	slices.SortStableFunc(left, func(a, b *namedFile) int { return cmp.Compare(laterPart(b.link), laterPart(a.link)) })
	for len(left) > 0 {
		var wait []*namedFile
		for _, f := range left {
			path := to.Links[f.key]
			if path != f.link && slices.ContainsFunc(left, func(o *namedFile) bool { return o != f && o.link == path }) {
				wait = append(wait, f)
			} else {
				out = append(out, f)
			}
		}
		if len(wait) == len(left) {
			f := wait[0]
			aside := filepath.Join(filepath.Dir(f.link), stem(f.link)+" - moving"+filepath.Ext(f.link))
			if there(aside) || os.Rename(f.link, aside) != nil {
				return append(out, wait...)
			}
			follow(f.link, aside)
			f.link = aside
		}
		left = wait
	}
	return out
}

var partEnd = regexp.MustCompile(` - pt(\d+)\.\w+$`)

func laterPart(link string) int {
	if m := partEnd.FindStringSubmatch(link); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

func reason(err error) string {
	var p *fs.PathError
	var l *os.LinkError
	switch {
	case errors.As(err, &l):
		return l.Err.Error() + "."
	case errors.As(err, &p):
		return p.Err.Error() + "."
	}
	return err.Error()
}

// companions lists the files that belong to a video by their name: subtitles, details and pictures.
func companions(link string) (out []string) {
	base := stem(link)
	list, _ := os.ReadDir(filepath.Dir(link))
	for _, f := range list {
		rest, ok := strings.CutPrefix(f.Name(), base)
		if ok && f.Name() != filepath.Base(link) && (strings.HasPrefix(rest, ".") || strings.HasPrefix(rest, "-")) && f.Type()&fs.ModeSymlink == 0 && !f.IsDir() {
			out = append(out, rest)
		}
	}
	return
}

// follow renames what belongs to a video along with it, without replacing anything.
func follow(old, new string) {
	if stem(old) == stem(new) && filepath.Dir(old) == filepath.Dir(new) {
		return
	}
	for _, rest := range companions(old) {
		if to := filepath.Join(filepath.Dir(new), stem(new)+rest); !there(to) {
			os.Rename(filepath.Join(filepath.Dir(old), stem(old)+rest), to)
		}
	}
}

// keepNames records where a title's files are now.
func (s *Service) keepNames(ctx context.Context, t *titled, before nameSet) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if t.kind == naming.Movies {
		link := ""
		if len(t.files) > 0 {
			link = t.files[0].link
		}
		_, err = tx.ExecContext(ctx, "UPDATE movies SET folder=?,link=? WHERE id=?", t.folder, link, t.id)
	} else if _, err = tx.ExecContext(ctx, "UPDATE shows SET folder=? WHERE id=?", t.folder, t.id); err == nil {
		for _, f := range t.files {
			for _, r := range f.refs {
				if _, err = tx.ExecContext(ctx, "UPDATE episodes SET link=? WHERE show_id=? AND season=? AND number=?", f.link, t.id, r.Season, r.Number); err != nil {
					return err
				}
			}
		}
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// nameFor finds a name for a file that's being linked. The old one stays when only the release changes,
// unless the name says something about the release.
func nameFor(p naming.Profile, dir string, new, old naming.Facts, link, ext string) string {
	name := p.FileName(new)
	if link != "" && strings.EqualFold(filepath.Ext(link), ext) && slices.Equal(new.Episodes, old.Episodes) && new.Part == old.Part {
		was := new
		was.Release, was.File, was.Service = old.Release, old.File, old.Service
		if p.FileName(was) == name {
			return link
		}
	}
	return filepath.Join(dir, name+strings.ToLower(ext))
}

// NamingPreview shows what a profile makes of titles in the library.
type NamingPreview struct {
	Folder   string            `json:"folder"`
	Season   string            `json:"season"`
	Special  string            `json:"special"`
	File     string            `json:"file"`
	Several  string            `json:"several"` // a file with two episodes
	Example  string            `json:"example"` // the title it's about
	Checks   []naming.Check    `json:"checks"`
	Problems map[string]string `json:"problems"`
	Steady   bool              `json:"steady"`
}

func (s *Service) PreviewNaming(ctx context.Context, p naming.Profile) (*NamingPreview, error) {
	if err := aKind(p.Kind); err != nil {
		return nil, err
	}
	out := &NamingPreview{Problems: p.Problems(), Checks: []naming.Check{}, Steady: p.Steady()}
	f := naming.Facts{Title: "Blade Runner", Original: "Blade Runner", Year: 1982, TMDB: 78, IMDB: "tt0083658", Rating: "R", Collection: "Blade Runner Collection",
		Release: "Blade.Runner.1982.The.Final.Cut.2160p.UHD.BluRay.REMUX.DV.HDR.HEVC.TrueHD.Atmos.7.1-GROUP", File: "Blade.Runner.1982.The.Final.Cut.2160p.UHD.BluRay.REMUX.DV.HDR.HEVC.TrueHD.Atmos.7.1-GROUP", Service: "TorBox"}
	if p.Kind == naming.Shows {
		f = naming.Facts{Title: "The Office", Original: "The Office", Year: 2005, TMDB: 2316, TVDB: 73244, IMDB: "tt0386676", Rating: "TV-14", Season: 2, Episodes: []int{4}, Absolute: []int{10}, Aired: "2005-10-11", EpisodeTitle: "The Fire",
			Release: "The.Office.S02E04.1080p.WEB-DL.DDP5.1.H.264-GROUP", File: "The.Office.S02E04.1080p.WEB-DL.DDP5.1.H.264-GROUP", Service: "TorBox"}
		var id string
		err := s.db.QueryRowContext(ctx, "SELECT id FROM shows WHERE folder<>'' ORDER BY created_at DESC LIMIT 1").Scan(&id)
		if err == nil {
			if t, err := s.titled(ctx, p.Kind, id); err == nil {
				if n := slices.IndexFunc(t.files, func(x *namedFile) bool { return x.facts.Season > 0 }); n >= 0 {
					f = t.files[n].facts
				}
			}
		}
	} else {
		var id string
		if err := s.db.QueryRowContext(ctx, "SELECT id FROM movies WHERE link<>'' ORDER BY created_at DESC LIMIT 1").Scan(&id); err == nil {
			if t, err := s.titled(ctx, p.Kind, id); err == nil && len(t.files) > 0 {
				f = t.files[0].facts
			}
		}
	}
	out.Example = f.Title
	if len(out.Problems) > 0 {
		return out, nil
	}
	out.Folder, out.File = p.FolderName(f), p.FileName(f)+".mkv"
	if p.Kind == naming.Shows {
		special := f
		special.Season = 0
		out.Season, out.Special = p.SeasonName(f), p.SeasonName(special)
		two := f
		two.Episodes = []int{f.Episodes[0], f.Episodes[0] + 1}
		if len(f.Absolute) > 0 {
			two.Absolute = []int{f.Absolute[0], f.Absolute[0] + 1}
		}
		out.Several = p.FileName(two) + ".mkv"
	}
	out.Checks = naming.Checks(p.Kind, out.Folder, out.Season, out.Special, out.File)
	return out, nil
}

// ForeignNaming is how a connected Sonarr or Radarr names things, as a profile to start from.
type ForeignNaming struct {
	From    string         `json:"from"`
	Profile naming.Profile `json:"profile"`
	Left    []string       `json:"left"` // parts Cachearr has nothing for
	Error   string         `json:"error"`
}

func (s *Service) ForeignNaming(ctx context.Context) ([]*ForeignNaming, error) {
	list, err := s.conn.Ready(ctx, adapter.Manager)
	if err != nil {
		return nil, err
	}
	out := []*ForeignNaming{}
	for _, m := range list {
		x, ok := m.Service.(adapter.Namer)
		if !ok {
			continue
		}
		kind := naming.Movies
		if x.Shows() {
			kind = naming.Shows
		}
		f := &ForeignNaming{From: m.Name, Left: []string{}, Profile: naming.BuiltIn(kind)[0]}
		out = append(out, f)
		p := &f.Profile
		p.ID, p.BuiltIn, p.Name, p.Description = "", false, "Like "+m.Name, ""
		if r := []rune(p.Name); len(r) > 40 {
			p.Name = string(r[:40])
		}
		n, err := x.Naming(ctx)
		if err != nil {
			f.Error = err.Error()
			continue
		}
		for to, from := range map[*string]string{&p.Folder: n.Folder, &p.Season: n.Season, &p.File: n.File} {
			if from != "" {
				var left []string
				*to, left = naming.Adopt(from)
				f.Left = append(f.Left, left...)
			}
		}
		if p.Colon = n.Colon; n.Repeat {
			p.Several = "repeat"
		}
	}
	return out, nil
}
