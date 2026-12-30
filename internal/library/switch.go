package library

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/jobs"
	"cachearr/internal/naming"
	"cachearr/internal/release"
)

// Switching a library to another episode order gives its files other numbers and names. A show is switched
// as a whole or not at all: if one of its files has no clear place in the other order, it stays as it is.

const (
	bySwitch       = "order" // the kind these have among the renamings
	jobOrderCheck  = "order.check"
	acknowledgment = "I Acknowledge"
)

// later is a reason to try again in a few minutes.
type later struct{ why string }

func (l *later) Error() string { return l.why }

// switching is what becomes of one show.
type switching struct {
	x     *Show
	to    string
	list  []*Episode // in the new order
	apart string     // why it can't be switched
	f     *fetched
	moves map[release.Ref][]release.Ref // where each episode goes
	holds map[release.Ref][]release.Ref // and what each new one is made of
	files []*switched
	odd   map[string]bool // files that are in doubt as it is
}

// switched is one episode file, or several that are one, with its new episodes.
type switched struct {
	old, new []release.Ref
	link     string
	copy     *Copy
	parts    []piece     // of an episode that's in several files from now on
	extra    []*switched // the other files of it, whose links go
	half     bool        // the new episode is longer than what's there
}

func (w *switched) stays() bool {
	return slices.Equal(w.old, w.new) && len(w.extra) == 0 && len(w.parts) == len(w.copy.parts)
}

func (s *Service) switching(ctx context.Context, meta adapter.MetadataSource, x *Show, to string) (*switching, error) {
	f, err := s.fetchShow(ctx, meta, x.Info.TMDB, to)
	if err != nil {
		return nil, err
	}
	w := &switching{x: x, to: to, f: f, list: f.list, moves: map[release.Ref][]release.Ref{}, holds: map[release.Ref][]release.Ref{}}
	switch {
	case f.info == nil:
		w.apart = "TMDB doesn't list this show any more."
		return w, nil
	case f.order != to:
		w.apart = f.apart
		return w, nil
	case len(f.list) == 0:
		w.apart = to + " has no episodes for this show."
		return w, nil
	}
	seasons, err := s.episodes(ctx, x.ID)
	if err != nil {
		return nil, err
	}
	var now []*Episode
	for _, n := range seasons {
		now = append(now, n.Episodes...)
	}
	// The two lists are always compared the same way around, so switching back undoes a switch.
	if to == adapter.ByTVDB {
		for at, h := range tieTo(f.info, plainly(now), plainly(f.list)) {
			for _, r := range h.Refs {
				w.moves[r] = append(w.moves[r], at)
			}
		}
	} else {
		for at, h := range tieTo(f.info, plainly(f.list), plainly(now)) {
			w.moves[at] = append(w.moves[at], h.Refs...)
		}
	}
	for old, new := range w.moves {
		slices.SortFunc(new, release.Ref.Compare)
		for _, r := range new {
			w.holds[r] = append(w.holds[r], old)
		}
	}
	for _, old := range w.holds {
		slices.SortFunc(old, release.Ref.Compare)
	}
	w.place(now)
	return w, nil
}

func plainly(list []*Episode) (out []adapter.Episode) {
	for _, e := range list {
		out = append(out, adapter.Episode{Season: e.Season, Number: e.Number, Title: e.Title, Aired: e.Aired, Runtime: e.Runtime})
	}
	return out
}

func code(refs ...release.Ref) string {
	var n []int
	for _, r := range refs {
		n = append(n, r.Number)
	}
	return naming.Code(refs[0].Season, n)
}

// place finds the new episodes of each file.
func (w *switching) place(now []*Episode) {
	by := map[string]*switched{}
	for _, e := range now {
		if e.link == "" || e.Copy == nil {
			continue
		}
		f := by[e.link]
		if f == nil {
			f = &switched{link: e.link, copy: e.Copy}
			by[e.link] = f
			w.files = append(w.files, f)
		}
		f.old = append(f.old, e.ref())
		if len(w.moves[e.ref()]) == 0 {
			w.apart = fmt.Sprintf("%s doesn't say which episode %s “%s” is.", w.to, code(e.ref()), e.Title)
			return
		}
		for _, r := range w.moves[e.ref()] {
			if !slices.Contains(f.new, r) {
				f.new = append(f.new, r)
			}
		}
	}
	claims := map[release.Ref][]*switched{}
	files := w.files
	w.files = nil
	for _, f := range files {
		slices.SortFunc(f.new, release.Ref.Compare)
		for i, r := range f.new {
			if r.Season != f.new[0].Season || r.Number != f.new[0].Number+i {
				w.apart = fmt.Sprintf("On %s, the episodes in the file of %s don't follow each other.", w.to, code(f.old...))
				return
			}
		}
		n := len(f.copy.parts)
		switch {
		case n < 2 || len(f.new) == 1:
			f.parts = f.copy.parts
			w.files = append(w.files, f)
		case n == len(f.new): // each part is an episode from now on
			for i, p := range f.copy.parts {
				c := *f.copy
				c.target, c.Size, c.parts = p.Target, p.Size, nil
				w.files = append(w.files, &switched{old: f.old, new: f.new[i : i+1], link: partLink(f.link, i+1, p.Target), copy: &c})
			}
		default:
			w.apart = fmt.Sprintf("%s is in %d files here, and %d episodes on %s.", code(f.old...), n, len(f.new), w.to)
			return
		}
	}
	for _, f := range w.files {
		for _, r := range f.new {
			claims[r] = append(claims[r], f)
		}
	}
	for _, r := range slices.SortedFunc(maps.Keys(claims), release.Ref.Compare) {
		list := claims[r]
		have := 0
		for _, f := range list {
			for _, o := range w.holds[r] {
				if slices.Contains(f.old, o) {
					have++
				}
			}
		}
		if len(list) == 1 {
			list[0].half = have < len(w.holds[r])
			continue
		}
		first := list[0]
		for _, f := range list {
			if len(f.new) > 1 || len(f.copy.parts) > 1 || f.copy.Hash != first.copy.Hash || f.copy.serviceID != first.copy.serviceID {
				w.apart = fmt.Sprintf("On %s, %s is one episode, and you have it in files from different releases.", w.to, code(r))
				return
			}
			first.parts = append(first.parts, piece{f.copy.target, f.copy.Size})
		}
		first.extra, first.half = list[1:], have < len(w.holds[r])
		w.files = slices.DeleteFunc(w.files, func(f *switched) bool { return slices.Contains(first.extra, f) })
	}
}

// titled describes the show as it will be, with the names its files have now.
func (w *switching) titled() *titled {
	t := &titled{kind: naming.Shows, id: w.x.ID, title: w.x.Info.Title, folder: w.x.folder, facts: showFacts(&w.x.Info)}
	at, before := map[release.Ref]*Episode{}, map[int]int{}
	for _, e := range w.list {
		at[e.ref()] = e
		before[e.Season]++
	}
	files := slices.Clone(w.files)
	slices.SortFunc(files, func(a, b *switched) int { return a.new[0].Compare(b.new[0]) })
	for _, f := range files {
		var es []*Episode
		for _, r := range f.new {
			es = append(es, at[r])
		}
		n := 0
		for season, count := range before {
			if season > 0 && season < f.new[0].Season {
				n += count
			}
		}
		c := *f.copy
		c.parts = f.parts
		t.files = append(t.files, &namedFile{key: code(f.new[0]), link: f.link, facts: c.facts().into(episodeFacts(&w.x.Info, es, n)), refs: f.new})
	}
	return t
}

// chosenFor is what a person or a search noted about an episode, apart from its file.
type chosenFor struct {
	Wanted   bool   `json:"w"`
	Pinned   bool   `json:"p"`
	Note     string `json:"n"`
	Misses   int    `json:"m"`
	Searched int64  `json:"s"`
	Next     int64  `json:"x"`
}

func both(list []chosenFor) chosenFor {
	out := list[0]
	for _, c := range list[1:] {
		out.Wanted, out.Pinned = out.Wanted || c.Wanted, out.Pinned || c.Pinned
		out.Note, out.Misses = cmp.Or(out.Note, c.Note), min(out.Misses, c.Misses)
		out.Searched, out.Next = max(out.Searched, c.Searched), min(out.Next, c.Next)
	}
	return out
}

// left is what the new order has no exact place for, kept for a switch back.
type left struct {
	Had   map[string]chosenFor `json:"had"`  // by the old number
	Made  map[string]chosenFor `json:"made"` // what became of it, by the new one
	Rows  map[string][]keptRow `json:"rows"`
	Parts map[int64]string     `json:"parts"` // of events
	// What was recorded about episodes that were joined or split, and what became of that. If nothing
	// was added since, a switch back restores it as it was.
	Before map[string][]keptRow `json:"before"`
	After  map[string][]keptRow `json:"after"`
}

type keptRow map[string]any

func dotted(r release.Ref) string { return fmt.Sprintf("%d.%d", r.Season, r.Number) }

func rowsOf(ctx context.Context, tx *sql.Tx, query string, args ...any) (out []keptRow, _ error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		vals, at := make([]any, len(names)), make([]any, len(names))
		for i := range vals {
			at[i] = &vals[i]
		}
		if err := rows.Scan(at...); err != nil {
			return nil, err
		}
		r := keptRow{}
		for i, n := range names {
			r[n] = vals[i]
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (r keptRow) num(name string) int {
	switch v := r[name].(type) {
	case int64:
		return int(v)
	case int:
		return v
	}
	return 0
}

func (r keptRow) text(name string) string { v, _ := r[name].(string); return v }

func (r keptRow) ref() release.Ref {
	return release.Ref{Season: r.num("season"), Number: r.num("number")}
}

func (r keptRow) at(ref release.Ref) keptRow {
	c := maps.Clone(r)
	c["season"], c["number"] = ref.Season, ref.Number
	return c
}

func (r keptRow) insert(ctx context.Context, tx *sql.Tx, table string) error {
	if id, ok := r["id"]; ok && id != nil { // another title may have got it meanwhile
		if x, ok := id.(json.Number); ok {
			id, _ = x.Int64()
		}
		var taken bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM "+table+" WHERE id=?)", id).Scan(&taken); err != nil {
			return err
		} else if taken {
			r = maps.Clone(r)
			r["id"] = nil
		}
	}
	names := slices.Sorted(maps.Keys(r))
	vals := make([]any, len(names))
	for i, n := range names {
		vals[i] = r[n]
		if x, ok := r[n].(json.Number); ok {
			vals[i], _ = x.Int64()
		}
	}
	_, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO "+table+"("+strings.Join(names, ",")+") VALUES("+strings.TrimSuffix(strings.Repeat("?,", len(names)), ",")+")", vals...)
	return err
}

// The tables that know episodes by number, and what makes two rows of the same episode one.
var numbered = []struct {
	table, show string
	same        []string
}{
	{"episode_copies", "show_id", []string{"hash", "target", "linked_at", "current"}},
	{"backups", "title_id", []string{"service_id", "hash", "target"}},
	{"episode_results", "show_id", []string{"place"}},
	{"matched", "title_id", []string{"release", "file", "part"}},
	{"wrong_releases", "title_id", []string{"hash"}},
	{"coming", "title_id", nil},
	{"numbers", "title_id", nil},
	{"arrivals", "title_id", []string{"at", "kind"}},
}

// apply gives a show its new episodes in the database, with everything that's known about the old ones.
func (w *switching) apply(ctx context.Context, tx *sql.Tx) error {
	id := w.x.ID
	var kept, was left
	var data string
	if err := tx.QueryRowContext(ctx, "SELECT data FROM numbering_left WHERE show_id=?", id).Scan(&data); err == nil {
		d := json.NewDecoder(strings.NewReader(data))
		d.UseNumber()
		if err := d.Decode(&was); err != nil {
			return err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	kept = left{map[string]chosenFor{}, map[string]chosenFor{}, map[string][]keptRow{}, map[int64]string{}, map[string][]keptRow{}, map[string][]keptRow{}}
	old, err := rowsOf(ctx, tx, "SELECT * FROM episodes WHERE show_id=? ORDER BY season,number", id)
	if err != nil {
		return err
	}
	now := map[release.Ref]chosenFor{}
	for _, r := range old {
		c := chosenFor{r.num("wanted") > 0, r.num("pinned") > 0, r.text("note"), r.num("misses"), int64(r.num("searched_at")), int64(r.num("next_at"))}
		now[r.ref()], kept.Had[dotted(r.ref())] = c, c
	}
	tables := map[string][]keptRow{}
	for _, t := range numbered {
		if tables[t.table], err = rowsOf(ctx, tx, "SELECT * FROM "+t.table+" WHERE "+t.show+"=? ORDER BY season,number,rowid", id); err != nil && strings.Contains(err.Error(), "rowid") {
			tables[t.table], err = rowsOf(ctx, tx, "SELECT * FROM "+t.table+" WHERE "+t.show+"=? ORDER BY season,number", id)
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+t.table+" WHERE "+t.show+"=?", id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM episodes WHERE show_id=?", id); err != nil {
		return err
	}
	links := map[release.Ref]string{}
	for _, f := range w.files {
		for _, r := range f.new {
			links[r] = f.link
		}
	}
	for _, e := range w.list {
		r := e.ref()
		c := chosenFor{Wanted: w.x.Follow && e.Season > 0}
		var from []chosenFor
		same := len(w.holds[r]) > 0
		for _, o := range w.holds[r] {
			from = append(from, now[o])
			same = same && was.Made[dotted(o)] == now[o]
		}
		if before, ok := was.Had[dotted(r)]; ok && (same || len(from) == 0) {
			c = before // nothing changed since it was switched the other way
		} else if len(from) > 0 {
			c = both(from)
		}
		kept.Made[dotted(r)] = c
		e.Wanted = c.Wanted
		if err := saveEpisode(ctx, tx, id, e); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE episodes SET pinned=?,note=?,misses=?,searched_at=?,next_at=?,link=? WHERE show_id=? AND season=? AND number=?", c.Pinned, c.Note, c.Misses, c.Searched, c.Next, links[r], id, r.Season, r.Number); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM seasons WHERE show_id=?1 AND number NOT IN (SELECT season FROM episodes WHERE show_id=?1)", id); err != nil {
		return err
	}
	for _, t := range numbered {
		if err := w.move(ctx, tx, t.table, t.same, tables[t.table], &kept, &was); err != nil {
			return fmt.Errorf("%s: %w", t.table, err)
		}
		now, err := rowsOf(ctx, tx, "SELECT * FROM "+t.table+" WHERE "+t.show+"=?", id)
		if err != nil {
			return err
		}
		for _, r := range now {
			if g := w.group(r.ref(), false); g != "" {
				kept.After[t.table+"|"+g] = append(kept.After[t.table+"|"+g], r)
			}
		}
	}
	if err := w.moveEvents(ctx, tx, &kept, was.Parts); err != nil {
		return err
	}
	b, _ := json.Marshal(kept)
	if _, err := tx.ExecContext(ctx, "INSERT INTO numbering_left VALUES(?,?) ON CONFLICT DO UPDATE SET data=excluded.data", id, string(b)); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE shows SET numbering=?,apart='' WHERE id=?", stored(w.to), id)
	return err
}

func (w *switching) move(ctx context.Context, tx *sql.Tx, table string, same []string, rows []keptRow, kept, was *left) error {
	rows, err := w.restore(ctx, tx, table, rows, kept, was)
	if err != nil {
		return err
	}
	joined := map[release.Ref]*switched{}
	half := map[release.Ref]bool{}
	for _, f := range w.files {
		half[f.new[0]] = f.half
		if len(f.extra) > 0 {
			joined[f.new[0]] = f
		}
	}
	seen := map[string]release.Ref{} // the same thing about two episodes that are one now is said once
	put := func(r keptRow, id any, from release.Ref) error {
		key := dotted(r.ref())
		for _, c := range same {
			key += fmt.Sprintf("|%v", r[c])
		}
		if other, ok := seen[key]; ok && other != from {
			return nil
		}
		seen[key] = from
		if _, ok := r["id"]; ok {
			r["id"] = id
		}
		return r.insert(ctx, tx, table)
	}
	pieces := map[string][]keptRow{} // backups of files that become parts, by episode and service
	var order []string
	for _, r := range rows {
		ref := r.ref()
		if ref.Season < 0 || ref.Number < 1 { // the show itself, or a whole season
			if err := r.insert(ctx, tx, table); err != nil {
				return err
			}
			continue
		}
		new := w.moves[ref]
		if len(new) == 0 {
			kept.Rows[table] = append(kept.Rows[table], r)
			continue
		}
		parts := unpacked(r.text("parts"))
		for i, at := range new {
			c, id := r.at(at), r["id"]
			if i > 0 {
				id = nil
			}
			switch table {
			case "numbers":
				if i > 0 {
					continue // it gets its own when it's needed
				}
			case "arrivals":
				if i > 0 {
					c["size"] = 0
				}
			case "episode_copies", "backups":
				c["named"] = w.follows(r)
				if len(parts) > 1 && len(parts) == len(new) {
					c["target"], c["size"], c["parts"] = parts[i].Target, parts[i].Size, ""
				}
				if f := joined[at]; f != nil && table == "backups" {
					k := dotted(at) + "|" + r.text("service_id")
					if pieces[k] == nil {
						order = append(order, k)
					}
					pieces[k] = append(pieces[k], c)
					continue
				} else if f != nil && c.num("current") > 0 {
					if c.text("target") != f.copy.target {
						continue
					}
					size := int64(0)
					for _, p := range f.parts {
						size += p.Size
					}
					c["parts"], c["size"], c["seconds"] = packed(f.parts), size, 0
				}
				if table == "episode_copies" && c.num("current") > 0 {
					if half[at] && c.text("doubt") == "" {
						c["doubt"] = onlyHalf
					} else if !half[at] && c.text("doubt") == onlyHalf {
						c["doubt"] = ""
					}
				}
			}
			if err := put(c, id, ref); err != nil {
				return err
			}
		}
	}
	for _, k := range order { // only a backup of every part is one of the episode
		list := pieces[k]
		at := list[0].ref()
		var parts []piece
		size := int64(0)
		for _, r := range list {
			if r.text("hash") == list[0].text("hash") {
				parts = append(parts, piece{r.text("target"), int64(r.num("size"))})
				size += int64(r.num("size"))
			}
		}
		if len(parts) == len(joined[at].parts) {
			list[0]["parts"], list[0]["size"] = packed(parts), size
			if err := put(list[0], list[0]["id"], at); err != nil {
				return err
			}
		}
	}
	for _, r := range was.Rows[table] {
		if err := r.insert(ctx, tx, table); err != nil {
			return err
		}
	}
	return nil
}

// group names the episodes that were joined or split together, by the first on TheTVDB, or is empty for one
// that's a single episode on both sides.
func (w *switching) group(r release.Ref, old bool) string {
	here, there := w.holds, w.moves
	if old {
		here, there = w.moves, w.holds
	}
	mine, theirs := []release.Ref{r}, here[r]
	if len(theirs) == 0 {
		return ""
	}
	for grown := true; grown; {
		grown = false
		for _, t := range theirs {
			for _, m := range there[t] {
				if slices.Contains(mine, m) {
					continue
				}
				mine, grown = append(mine, m), true
				for _, x := range here[m] {
					if !slices.Contains(theirs, x) {
						theirs = append(slices.Clone(theirs), x)
					}
				}
			}
		}
	}
	if len(mine) == 1 && len(theirs) == 1 {
		return ""
	}
	if (w.to == adapter.ByTVDB) == old {
		mine = theirs
	}
	return dotted(slices.MinFunc(mine, release.Ref.Compare))
}

// Reading a file now and then changes these, which says nothing about what's recorded.
var fleeting = []string{"check_at", "ok_at", "looked_at", "read_at", "due", "due_at"}

func untouched(a, b []keptRow) bool {
	list := func(rows []keptRow) (out []string) {
		for _, r := range rows {
			line := ""
			for _, k := range slices.Sorted(maps.Keys(r)) {
				if !slices.Contains(fleeting, k) {
					line += fmt.Sprintf("%s=%v|", k, r[k])
				}
			}
			out = append(out, line)
		}
		slices.Sort(out)
		return out
	}
	return slices.Equal(list(a), list(b))
}

// restore puts back what was recorded about joined and split episodes, and returns the rows that are left.
func (w *switching) restore(ctx context.Context, tx *sql.Tx, table string, rows []keptRow, kept, was *left) (rest []keptRow, _ error) {
	groups := map[string][]keptRow{}
	for _, r := range rows {
		if g := w.group(r.ref(), true); g != "" {
			groups[table+"|"+g] = append(groups[table+"|"+g], r)
		} else {
			rest = append(rest, r)
		}
	}
	for _, g := range slices.Sorted(maps.Keys(groups)) {
		kept.Before[g] = groups[g]
		if len(was.After[g]) == 0 || !untouched(was.After[g], groups[g]) {
			rest = append(rest, groups[g]...)
			continue
		}
		for _, r := range was.Before[g] {
			if err := r.insert(ctx, tx, table); err != nil {
				return nil, err
			}
		}
	}
	return rest, nil
}

const onlyHalf = "It may hold only a part of this episode, which was several episodes before the order was switched."

// moveEvents keeps each episode's history with it.
func (w *switching) moveEvents(ctx context.Context, tx *sql.Tx, kept *left, was map[int64]string) error {
	rows, err := rowsOf(ctx, tx, "SELECT id,part FROM events WHERE ref=? AND ref<>'' AND part<>''", w.x.ID)
	if err != nil {
		return err
	}
	for _, r := range rows {
		id, old := int64(r.num("id")), r.text("part")
		new, ok := was[id]
		if !ok {
			var refs []release.Ref
			for _, x := range strings.Fields(old) {
				a, b, _ := strings.Cut(x, "x")
				season, _ := strconv.Atoi(a)
				number, _ := strconv.Atoi(b)
				at := release.Ref{Season: season, Number: number}
				to := w.moves[at]
				if number == 0 {
					to = []release.Ref{at}
				} else if len(to) == 0 {
					kept.Parts[id] = old
				}
				for _, t := range to {
					if !slices.Contains(refs, t) {
						refs = append(refs, t)
					}
				}
			}
			// One that a switch back couldn't work out is kept.
			var again []release.Ref
			for _, t := range refs {
				for _, o := range w.holds[t] {
					if !slices.Contains(again, o) {
						again = append(again, o)
					}
				}
			}
			if new = part(refs...); part(again...) != old {
				kept.Parts[id] = old
			}
			if len(refs) == 0 {
				new = " none "
			}
		}
		if new != old {
			if _, err := tx.ExecContext(ctx, "UPDATE events SET part=? WHERE id=?", new, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// oddFiles are those that look like another episode's by their names.
func (s *Service) oddFiles(ctx context.Context, x *Show) (map[string]bool, error) {
	all, err := s.episodes(ctx, x.ID)
	if err != nil {
		return nil, err
	}
	odd := map[string]bool{}
	for season, o := range orders(s.series(ctx, x, all), all) {
		for _, m := range append(slices.Clone(o.Wrong), o.Doubt...) {
			if _, e := episodeOf(all, release.Ref{Season: season, Number: m.Number}); e != nil && e.Copy != nil {
				odd[e.Copy.target] = true
			}
		}
	}
	return odd, nil
}

// follows says which order's numbers a file's name has, once the show is switched.
func (w *switching) follows(r keptRow) string {
	was := r.text("named")
	switch {
	case strings.TrimPrefix(was, "-") == w.to:
		return ""
	case was != "":
		return was
	case w.odd[r.text("target")]:
		return "-" + w.x.Order
	}
	return w.x.Order
}

// switchShow moves one show to the other order: first in the database, then its files. After an interruption
// it goes on with the files.
func (s *Service) switchShow(ctx context.Context, batch, id, to string) (int, error) {
	ctx, release, err := s.claim(ctx, id, false)
	if err != nil {
		return 0, err
	}
	defer release()
	s.moving.Lock()
	defer s.moving.Unlock()
	x, err := s.show(ctx, id)
	if err != nil {
		return 0, err
	}
	var w *switching
	if x.Order != to {
		meta, err := s.metadata(ctx)
		if err != nil {
			return 0, err
		}
		t, err := s.titledShow(ctx, x)
		if err != nil {
			return 0, err
		}
		if on, _ := s.nowPlaying(ctx); s.isPlaying(ctx, t, on) {
			return 0, errPlaying
		}
		if w, err = s.switching(ctx, meta, x, to); err != nil {
			if ctx.Err() != nil {
				return 0, ctx.Err()
			}
			return 0, &later{explain(err).Error() + " Cachearr tries again in a few minutes."}
		}
		if w.apart != "" {
			s.db.ExecContext(ctx, "UPDATE shows SET apart=? WHERE id=?", w.apart, id)
			return 0, &Stop{w.apart}
		}
		if w.odd, err = s.oddFiles(ctx, x); err != nil {
			return 0, err
		}
		marks, err := s.readMarks(ctx, w)
		if err != nil {
			return 0, err
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return 0, err
		}
		defer tx.Rollback()
		if err := errors.Join(w.apply(ctx, tx), s.keepMarks(ctx, tx, batch, id, marks), s.setAside(ctx, tx, id)); err != nil {
			return 0, err
		}
		if err := tx.Commit(); err != nil {
			return 0, err
		}
		s.mu.Lock()
		delete(s.learned, id)
		delete(s.early, id)
		s.mu.Unlock()
		s.saveOrders(ctx, id, w.f.others)
		if x, err = s.show(ctx, id); err != nil {
			return 0, err
		}
	}
	if x.folder == "" {
		return 0, nil
	}
	t, err := s.titledShow(ctx, x)
	if err != nil {
		return 0, err
	}
	p, err := s.naming(ctx, naming.Shows)
	if err != nil {
		return 0, err
	}
	names := t.wants(p)
	names.Folder, names.Links = t.within(names) // the show's folder keeps its name
	before := t.now()
	n, failed := t.move(names)
	if w != nil {
		for _, f := range w.files {
			if len(f.extra) == 0 {
				continue
			}
			i := slices.IndexFunc(t.files, func(x *namedFile) bool { return slices.Equal(x.refs, f.new) })
			if err := linkAll(f.copy.target, t.files[i].link, f.parts); err != nil {
				failed = &Stop{"A part of " + code(f.new...) + " couldn't be linked: " + reason(err)}
				continue
			}
			for k, e := range f.extra {
				follow(e.link, partLink(t.files[i].link, k+2, e.copy.target))
				unlinkEpisode(e.link)
			}
		}
	}
	if err := s.keepNames(context.WithoutCancel(ctx), t, before); err != nil {
		return n, err
	}
	s.dressShow(ctx, x)
	s.dressEpisodes(ctx, id)
	s.tell(ctx, id, t.folder)
	s.hub.Publish(ShowTopic)
	return n, failed
}

// within gives the names of files without another name for the show's folder.
func (t *titled) within(to nameSet) (string, map[string]string) {
	out := map[string]string{}
	for k, link := range to.Links {
		out[k] = t.folder + strings.TrimPrefix(link, to.Folder)
	}
	return t.folder, out
}

// SwitchPlan is what switching the library would do.
type SwitchPlan struct {
	Order    string         `json:"order"`
	At       int64          `json:"at"` // when it was finished, or 0
	Done     int            `json:"done"`
	Total    int            `json:"total"`
	Error    string         `json:"error"`
	Shows    []*PlannedShow `json:"shows"`  // those with other numbers, or that can't be switched
	Titled   int            `json:"titled"` // more shows where only titles in names change
	Same     int            `json:"same"`   // and those where nothing does
	Files    int            `json:"files"`  // renamed in all
	Servers  []SwitchServer `json:"servers"`
	Behind   bool           `json:"behind"` // some people's progress can't be moved
	Affected int            `json:"affected"`
}

type PlannedShow struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Year    int      `json:"year"`
	Moved   int      `json:"moved"` // files with other numbers
	Renamed int      `json:"renamed"`
	Files   []Rename `json:"files,omitempty"` // only for the list of changes
	Stays   string   `json:"stays"`           // why it can't be switched
}

// SwitchServer is a media server that has to follow.
type SwitchServer struct {
	Name   string       `json:"name"`
	Type   string       `json:"type"`
	Orders []OtherOrder `json:"orders"` // libraries that still have to be changed
	Others string       `json:"others"` // whose progress can't be moved, in plain words
	Error  string       `json:"error"`
}

func (s *Service) planned() *SwitchPlan {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switchTo == nil {
		return nil
	}
	c := *s.switchTo
	c.Shows, c.Servers = slices.Clone(c.Shows), slices.Clone(c.Servers)
	return &c
}

// Planned is everything the latest check found, with each file's new name.
func (s *Service) Planned() (*SwitchPlan, error) {
	if p := s.planned(); p != nil && p.At > 0 {
		return p, nil
	}
	return nil, &Stop{"Check what would change first."}
}

// CheckSwitch starts working out what a switch would do. Nothing is changed.
func (s *Service) CheckSwitch(ctx context.Context, order string) error {
	if err := anOrder(order); err != nil {
		return err
	}
	if order == adapter.ByTVDB {
		if _, err := s.lister(ctx); err != nil {
			return &Stop{"Add TheTVDB first, with your own key."}
		}
	}
	if last, err := s.lastRename(ctx, bySwitch); err != nil {
		return err
	} else if last != nil && last.Running {
		return &Stop{"Your library is being switched right now."}
	}
	s.mu.Lock()
	if s.switchTo != nil && s.switchTo.At == 0 && s.switchTo.Error == "" {
		s.mu.Unlock()
		return &Stop{"Cachearr is still checking."}
	}
	s.switchTo = &SwitchPlan{Order: order, Shows: []*PlannedShow{}, Servers: []SwitchServer{}}
	s.mu.Unlock()
	s.hub.Publish(OrderTopic)
	return s.queue.Add(ctx, jobs.Job{Type: jobOrderCheck, Key: jobOrderCheck, Payload: order, Priority: 20})
}

func (s *Service) planSwitch(ctx context.Context, order string) error {
	edit := func(do func(*SwitchPlan)) {
		s.mu.Lock()
		if s.switchTo == nil { // Cachearr was started again meanwhile
			s.switchTo = &SwitchPlan{Order: order, Shows: []*PlannedShow{}, Servers: []SwitchServer{}}
		}
		do(s.switchTo)
		s.mu.Unlock()
		s.hub.Publish(OrderTopic)
	}
	fail := func(err error) error {
		var stop *Stop
		msg := "Something went wrong."
		if errors.As(explain(err), &stop) {
			msg = stop.Message
		} else {
			s.log.Error("could not check a switch of the episode order", "error", err)
		}
		edit(func(p *SwitchPlan) { p.Error = msg })
		return nil
	}
	list, err := s.showList(ctx, "WHERE numbering<>? ORDER BY title", stored(order))
	if err != nil {
		return fail(err)
	}
	meta, err := s.metadata(ctx)
	if err != nil {
		return fail(err)
	}
	profile, err := s.naming(ctx, naming.Shows)
	if err != nil {
		return fail(err)
	}
	edit(func(p *SwitchPlan) { p.Total = len(list) })
	var wg sync.WaitGroup
	var mu sync.Mutex
	var failed error
	slots := make(chan struct{}, 4)
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	for _, x := range list {
		slots <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			defer func() { <-slots }()
			w, err := s.switching(ctx, meta, x, order)
			if err != nil {
				mu.Lock()
				failed = cmp.Or(failed, err)
				mu.Unlock()
				stop()
				return
			}
			edit(func(p *SwitchPlan) { p.count(w, profile) })
		})
	}
	wg.Wait()
	if failed != nil {
		return fail(failed)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	servers, err := s.followers(ctx, order)
	if err != nil {
		return fail(err)
	}
	edit(func(p *SwitchPlan) {
		slices.SortFunc(p.Shows, func(a, b *PlannedShow) int {
			return cmp.Or(cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)), cmp.Compare(a.Year, b.Year))
		})
		p.Servers, p.At = servers, s.Now().Unix()
		for _, v := range servers {
			p.Behind = p.Behind || p.Affected > 0 && v.Others != ""
		}
	})
	return nil
}

func (p *SwitchPlan) count(w *switching, profile naming.Profile) {
	p.Done++
	x := &PlannedShow{ID: w.x.ID, Title: w.x.Info.Title, Year: w.x.Info.Year, Stays: w.apart, Files: []Rename{}}
	if w.apart != "" {
		p.Shows = append(p.Shows, x)
		return
	}
	for _, f := range w.files {
		if !f.stays() {
			x.Moved++
		}
	}
	if w.x.folder != "" {
		t := w.titled()
		to := t.wants(profile)
		to.Folder, to.Links = t.within(to)
		if c := t.changes(to); c != nil {
			x.Files = c.Files
		}
	}
	x.Renamed = len(x.Files)
	p.Files += x.Renamed
	switch {
	case x.Moved > 0:
		p.Affected += x.Moved
		p.Shows = append(p.Shows, x)
	case len(x.Files) > 0:
		p.Titled++
	default:
		p.Same++
	}
}

// followers are the media servers, and what each still needs for another order.
func (s *Service) followers(ctx context.Context, order string) ([]SwitchServer, error) {
	list, err := s.inspectFor(ctx, order)
	if err != nil {
		return nil, err
	}
	ready, err := s.conn.Ready(ctx, adapter.MediaServer)
	if err != nil {
		return nil, err
	}
	out := []SwitchServer{}
	for _, v := range list {
		x := SwitchServer{Name: v.Name, Type: v.Type, Orders: v.Orders, Error: v.Error}
		for _, r := range ready {
			if r.ID != v.ID {
				continue
			}
			if k, ok := r.Service.(adapter.Keeper); !ok {
				x.Others = "Cachearr can't move anyone's progress on this server."
			} else if x.Others, err = k.Others(ctx); err != nil {
				x.Error = cmp.Or(x.Error, err.Error())
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// StartSwitch switches every show that can be. The person has seen the plan, and if someone's progress
// can't be moved, they typed that they know.
func (s *Service) StartSwitch(ctx context.Context, actor, order, typed string) error {
	p := s.planned()
	if p == nil || p.At == 0 || p.Order != order || s.Now().Unix()-p.At > 6*3600 {
		return &Stop{"Check what would change first."}
	}
	servers, err := s.followers(ctx, order)
	if err != nil {
		return err
	}
	behind := false
	for _, v := range servers {
		if v.Error != "" {
			return &Stop{v.Name + " can't be read right now. " + v.Error}
		}
		if len(v.Orders) > 0 {
			return &Stop{fmt.Sprintf("%s still numbers episodes like %s in %s. Change that first.", v.Name, v.Orders[0].Order, v.Orders[0].Name)}
		}
		behind = behind || p.Affected > 0 && v.Others != ""
	}
	if behind && !strings.EqualFold(strings.TrimSpace(typed), acknowledgment) {
		return &Stop{"Type " + acknowledgment + " to go on."}
	}
	list, err := s.showList(ctx, "WHERE numbering<>? ORDER BY title", stored(order))
	if err != nil {
		return err
	}
	stays := map[string]string{}
	for _, x := range p.Shows {
		if x.Stays != "" {
			stays[x.ID] = x.Stays
		}
	}
	if err := s.copyBefore(ctx); err != nil {
		return err
	}
	err = s.queueRenames(ctx, actor, bySwitch, "library.switching", func(tx *sql.Tx, batch string) error {
		for _, x := range list {
			if why := stays[x.ID]; why != "" {
				if _, err := tx.ExecContext(ctx, "UPDATE shows SET apart=? WHERE id=?", why, x.ID); err != nil {
					return err
				}
				continue
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO renames(batch,kind,title_id,title,state,wanted,at) VALUES(?,?,?,?,'waiting',?,?)", batch, bySwitch, x.ID, x.Info.Title, order, s.Now().Unix()); err != nil {
				return err
			}
		}
		// Those that stayed apart from this order before are at home now.
		if _, err := tx.ExecContext(ctx, "UPDATE shows SET apart='' WHERE numbering=?", stored(order)); err != nil {
			return err
		}
		return setOrder(ctx, tx, actor, order)
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.switchTo = nil
	s.mu.Unlock()
	s.hub.Publish(OrderTopic)
	return nil
}

// copyBefore keeps a copy of the database beside it, in case a switch goes wrong.
func (s *Service) copyBefore(ctx context.Context) error {
	var path string
	if err := s.db.QueryRowContext(ctx, "SELECT file FROM pragma_database_list WHERE name='main'").Scan(&path); err != nil || path == "" {
		return cmp.Or(err, errors.New("the database has no file"))
	}
	part, to := path+".before-switch.part", path+".before-switch.bak"
	os.Remove(part)
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO '"+strings.ReplaceAll(part, "'", "''")+"'"); err != nil {
		os.Remove(part)
		s.log.Error("could not copy the database before a switch", "error", err)
		return &Stop{"Cachearr couldn't copy its database first, so nothing was changed. Check that its config folder has room."}
	}
	return os.Rename(part, to)
}

const switchWait = 2 * time.Minute
