package library

import (
	"bytes"
	"cachearr/internal/files"
	"cachearr/internal/integrations"
	"cachearr/internal/sports"
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"cachearr/internal/adapter"
)

// SportFile is one linked file of an event.
type SportFile struct {
	Part     string          `json:"part"`
	Service  string          `json:"service"`
	Hash     string          `json:"hash"`
	Release  string          `json:"title"`
	Size     int64           `json:"size"`
	Score    int             `json:"score"`
	Points   json.RawMessage `json:"points"`
	Manual   bool            `json:"manual"`
	LinkedAt int64           `json:"linkedAt"`

	event, serviceID, target, link, shown string
	year, season, number                  int
	failedAt                              int64
}

func (s *Service) sportFiles(ctx context.Context, where string, args ...any) ([]*SportFile, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT event_id,part,service_id,service,hash,title,target,size,score,points,manual,link,shown,year,season,number,linked_at,failed_at FROM sport_files "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*SportFile{}
	for rows.Next() {
		f := &SportFile{}
		var points string
		if err := rows.Scan(&f.event, &f.Part, &f.serviceID, &f.Service, &f.Hash, &f.Release, &f.target, &f.Size, &f.Score, &points, &f.Manual, &f.link, &f.shown, &f.year, &f.season, &f.number, &f.LinkedAt, &f.failedAt); err != nil {
			return nil, err
		}
		f.Points = json.RawMessage(points)
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Service) serviceOf(ctx context.Context, id string) *integrations.Ready {
	all, _ := s.conn.Ready(ctx, adapter.Debrid)
	for n := range all {
		if all[n].ID == id {
			return &all[n]
		}
	}
	return nil
}

var firstYear = regexp.MustCompile(`\b(19|20)\d\d\b`)

// inShow says which show, season and number an event has in media servers.
func (e *SportEvent) inShow(l *Following, p *Program) (show string, season, number int) {
	show = l.Name
	switch {
	case l.Olympic:
		show = "Olympics " + l.Name
	case e.Home != "":
		if t := l.ours(&e.event); t != "" {
			show = t
		}
	case p != nil && p.Weekly:
		show = p.Name
		if first := strings.Fields(l.Name)[0]; !strings.HasPrefix(strings.ToLower(show), strings.ToLower(first)) {
			show = l.Name + " " + show
		}
	}
	on, _ := time.Parse(day, e.Day)
	season = on.Year()
	if y := firstYear.FindString(e.season); y != "" {
		season, _ = strconv.Atoi(y)
	}
	month := int(on.Month()) + 12*(on.Year()-season) // January's games come after December's
	if month < 1 || month > 24 {
		season, month = on.Year(), int(on.Month())
	}
	return show, season, month*100 + on.Day()
}

// arrange gives files their place in the library, all but those that have one.
func (s *Service) arrange(ctx context.Context, e *SportEvent, l *Following, list []*SportFile) error {
	set, err := s.savedSettings(ctx)
	if err != nil {
		return err
	}
	if set.Sports == "" {
		return &Stop{"Choose a sports folder in Settings."}
	}
	usual, err := s.SportSettings(ctx)
	if err != nil {
		return err
	}
	p := l.program(e.ProgramID)
	three := cmp.Or(e.Parts, programParts(p), usual.Parts) == "three"
	on, _ := time.Parse(day, e.Day)
	for _, f := range list {
		ext := filepath.Ext(f.target)
		side := f.Part == sports.Condensed || f.Part == sports.Highlights
		if p != nil && p.Appears == "show" {
			show, season, number := e.inShow(l, p)
			if number, err = s.freeNumber(ctx, e, f, show, season, number); err != nil {
				return err
			}
			name := e.Name
			if f.Part != sports.Whole && f.Part != sports.Full {
				name += " - " + f.Part
			}
			f.shown, f.year, f.season, f.number = show, 0, season, number
			show = files.Name(show)
			f.link = filepath.Join(set.Sports, "Shows", show, fmt.Sprintf("Season %d", season), fmt.Sprintf("%s - S%dE%d - %s - %s%s", files.Cut(show, 60), season, number, e.Day, files.Cut(files.Name(name), 110), ext))
			continue
		}
		title := e.Name
		if (three || side) && f.Part != sports.Whole && f.Part != sports.Full {
			title += " - " + f.Part
		}
		base := fmt.Sprintf("%s (%d)", files.Name(title), on.Year())
		folder := filepath.Join(set.Sports, "Events", base)
		var taken bool
		if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sport_files WHERE event_id<>? AND link LIKE ? ESCAPE '\\')", e.ID, likePrefix(folder+"/")).Scan(&taken); err != nil {
			return err
		}
		if taken { // two of the same name in a year
			folder += " " + e.Day
			title += " (" + e.Day + ")"
		}
		if n := slices.Index(e.spec.Parts, f.Part); !three && !side && n >= 0 && len(e.spec.Parts) > 1 {
			base += fmt.Sprintf(" - pt%d", n+1)
		}
		f.shown, f.year, f.season, f.number = title, on.Year(), 0, 0
		f.link = filepath.Join(folder, base+ext)
	}
	return nil
}

func programParts(p *Program) string {
	if p == nil {
		return ""
	}
	return p.Parts
}

func likePrefix(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s) + "%"
}

// freeNumber keeps two events of one day apart.
func (s *Service) freeNumber(ctx context.Context, e *SportEvent, f *SportFile, show string, season, number int) (int, error) {
	taken := map[int]bool{}
	rows, err := s.db.QueryContext(ctx, "SELECT number FROM sport_files WHERE shown=? AND season=? AND NOT (event_id=? AND part=?)", show, season, e.ID, f.Part)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			return 0, err
		}
		taken[n] = true
	}
	for _, o := range e.Files { // others that are being placed now
		if o != f && o.shown == show && o.season == season {
			taken[o.number] = true
		}
	}
	if !taken[number] {
		return number, rows.Err()
	}
	for n := number * 10; ; n++ {
		if !taken[n] {
			return n, rows.Err()
		}
	}
}

func (s *Service) linkEvent(f *SportFile) error {
	root := filepath.Dir(filepath.Dir(f.link))
	if filepath.Base(root) != "Events" {
		root = filepath.Dir(root)
	}
	if _, err := os.Stat(filepath.Dir(root)); err != nil {
		return &Stop{"The sports folder can't be reached. Check it in Settings."}
	}
	if err := os.MkdirAll(filepath.Dir(f.link), 0o775); err != nil {
		s.log.Error("could not create an event's folder", "error", err)
		return &Stop{"Cachearr can't write to the sports folder. Check its permissions."}
	}
	if err := files.Link(f.target, f.link); err != nil {
		s.log.Error("could not link an event", "error", err)
		return &Stop{"Cachearr couldn't create the link. A real file may already be there, or the folder may be read-only."}
	}
	return nil
}

func besideName(link string) string { return strings.TrimSuffix(link, filepath.Ext(link)) }

// dropFolder removes what Cachearr wrote beside a link that's gone, and folders that are empty then.
func (s *Service) dropFolder(ctx context.Context, f *SportFile) {
	dir := filepath.Dir(f.link)
	os.Remove(besideName(f.link) + ".nfo")
	os.Remove(besideName(f.link) + "-thumb.jpg")
	var left int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sport_files WHERE link LIKE ? ESCAPE '\\'", likePrefix(dir+"/")).Scan(&left); err != nil || left > 0 {
		return
	}
	if f.season == 0 {
		for _, n := range []string{"movie.nfo", "poster.jpg", "landscape.jpg", "fanart.jpg"} {
			os.Remove(filepath.Join(dir, n))
		}
		os.Remove(dir) // only succeeds if it's empty
		return
	}
	if os.Remove(dir) != nil {
		return
	}
	show := filepath.Dir(dir)
	if list, err := os.ReadDir(show); err == nil && !slices.ContainsFunc(list, func(d os.DirEntry) bool { return d.IsDir() }) {
		os.Remove(filepath.Join(show, "tvshow.nfo"))
		os.Remove(filepath.Join(show, "poster.jpg"))
		os.Remove(show)
	}
}

// dropFiles unlinks an event's files, or just one part.
func (s *Service) dropFiles(ctx context.Context, id, part string, all bool) error {
	q, args := "WHERE event_id=?", []any{id}
	if !all {
		q, args = q+" AND part=?", append(args, part)
	}
	list, err := s.sportFiles(ctx, q, args...)
	if err != nil {
		return err
	}
	for _, f := range list {
		if err := files.Unlink(f.link); err != nil {
			s.log.Error("could not remove a link", "path", f.link, "error", err)
			return &Stop{"Cachearr couldn't remove a link. Check that the sports folder can still be reached."}
		}
		if _, err := s.db.ExecContext(ctx, "DELETE FROM sport_files WHERE event_id=? AND part=?", id, f.Part); err != nil {
			return err
		}
		s.dropFolder(ctx, f)
		s.tell(ctx, id, filepath.Dir(f.link))
	}
	s.hub.Publish(SportTopic)
	if len(list) == 0 {
		return nil
	}
	_, err = s.db.ExecContext(ctx, "UPDATE sport_events SET status='wanted',next_at=? WHERE id=? AND status='available' AND NOT EXISTS (SELECT 1 FROM sport_files WHERE event_id=id)", s.Now().Unix(), id)
	return err
}

// RemoveEvent takes an event's files away, and doesn't look for it again.
func (s *Service) RemoveEvent(ctx context.Context, actor, id string) error {
	ctx, done, err := s.claim(ctx, id, true)
	if err != nil {
		return err
	}
	defer done()
	e, err := s.sportEvent(ctx, id)
	if err != nil {
		return err
	}
	if err := s.dropFiles(ctx, id, "", true); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE sport_events SET by_hand=-1,always=0,status='skipped',next_at=0,note='Removed. Cachearr doesn''t look for it.' WHERE id=?", id); err != nil {
		return err
	}
	s.hub.Publish(SportTopic)
	return addEvent(ctx, s.db, id, actor, "sport.removed", e.Name)
}

// reshape moves files after a choice about how events appear. Only one program's, if it's given.
func (s *Service) reshape(ctx context.Context, program string) error {
	list, err := s.eventIDs(ctx, "SELECT DISTINCT e.id FROM sport_events e JOIN sport_files f ON f.event_id=e.id WHERE ?1='' OR e.program_id=?1 OR e.id=?1", program)
	if err != nil {
		return err
	}
	for _, id := range list {
		if err := s.reshapeEvent(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) reshapeEvent(ctx context.Context, id string) error {
	ctx, done, err := s.claim(ctx, id, false)
	if err != nil {
		return err
	}
	defer done()
	e, err := s.sportEvent(ctx, id)
	if err != nil {
		return err
	}
	l, err := s.league(ctx, e.LeagueID)
	if err != nil {
		return err
	}
	s.linking.Lock()
	defer s.linking.Unlock()
	var old []SportFile
	for _, f := range e.Files {
		old = append(old, *f)
	}
	if err := s.arrange(ctx, e, l, e.Files); err != nil {
		return err
	}
	for n, f := range e.Files {
		if old[n].link == f.link {
			continue
		}
		if err := s.linkEvent(f); err != nil {
			return err
		}
		if _, err := s.db.ExecContext(ctx, "UPDATE sport_files SET link=?,shown=?,year=?,season=?,number=? WHERE event_id=? AND part=?", f.link, f.shown, f.year, f.season, f.number, id, f.Part); err != nil {
			return err
		}
	}
	told := map[string]bool{}
	for n, f := range e.Files {
		if old[n].link != f.link {
			if err := files.Unlink(old[n].link); err != nil {
				return err
			}
			s.dropFolder(ctx, &old[n])
			told[filepath.Dir(old[n].link)] = true
		}
		told[filepath.Dir(f.link)] = true
	}
	s.dressEvent(ctx, e, l, e.Files)
	for dir := range told {
		s.tell(ctx, id, dir)
	}
	s.hub.Publish(SportTopic)
	return nil
}

type sportNFO struct {
	XMLName  xml.Name
	Title    string     `xml:"title"`
	Show     string     `xml:"showtitle,omitempty"`
	Sort     string     `xml:"sorttitle,omitempty"`
	Season   int        `xml:"season,omitempty"`
	Episode  int        `xml:"episode,omitempty"`
	Year     int        `xml:"year,omitempty"`
	Aired    string     `xml:"aired,omitempty"`
	Released string     `xml:"premiered,omitempty"`
	Plot     string     `xml:"plot,omitempty"`
	Genres   []string   `xml:"genre"`
	Studio   string     `xml:"studio,omitempty"`
	Locked   bool       `xml:"lockdata"`
	IDs      []uniqueID `xml:"uniqueid"`
}

func (n sportNFO) bytes() []byte {
	b, _ := xml.MarshalIndent(n, "", "  ")
	return append([]byte(xml.Header), append(b, '\n')...)
}

// dressEvent writes details and pictures beside the files. Events play without them, so failures are only logged.
func (s *Service) dressEvent(ctx context.Context, e *SportEvent, l *Following, list []*SportFile) {
	set, _ := s.SportSettings(ctx)
	write := func(path string, b []byte) {
		if len(b) == 0 {
			return
		}
		if err := files.Write(path, b); err != nil {
			s.log.Warn("could not write an event's details", "error", err)
		}
	}
	plot := strings.Join(slices.DeleteFunc([]string{l.Name, e.Program, e.Venue, longDay(e.Day)}, func(x string) bool { return x == "" }), " · ")
	if set.Scores && e.result != "" {
		plot += "\n" + e.result
	}
	genres := []string{"Sports"}
	if l.Sport != "" {
		genres = append(genres, l.Sport)
	}
	for _, f := range list {
		dir, id := filepath.Dir(f.link), strings.TrimSpace(e.ID+" "+f.Part)
		label := ""
		if slices.Contains([]string{sports.EarlyPrelims, sports.Prelims, sports.MainCard}, f.Part) && !strings.Contains(filepath.Base(f.link), " - pt") {
			label = f.Part
		}
		n := sportNFO{Title: e.Name, Plot: plot, Genres: genres, Studio: l.Name, Locked: true, IDs: []uniqueID{{"sportarr", true, id}}}
		if f.season == 0 {
			n.XMLName.Local, n.Title, n.Year, n.Released = "movie", f.shown, f.year, e.Day
			write(filepath.Join(dir, "movie.nfo"), n.bytes())
			for name, kind := range map[string]string{"poster.jpg": "poster", "landscape.jpg": "thumb", "fanart.jpg": "fanart"} {
				tag := label
				if kind == "fanart" {
					tag = ""
				}
				b, _ := s.eventPicture(ctx, e, kind, tag)
				write(filepath.Join(dir, name), b)
			}
			continue
		}
		n.XMLName.Local, n.Show, n.Season, n.Episode, n.Aired = "episodedetails", f.shown, f.season, f.number, e.Day
		if f.Part != sports.Whole && f.Part != sports.Full {
			n.Title += " - " + f.Part
		}
		write(besideName(f.link)+".nfo", n.bytes())
		b, _ := s.eventPicture(ctx, e, "thumb", label)
		write(besideName(f.link)+"-thumb.jpg", b)
		show := filepath.Dir(dir)
		if _, err := os.Stat(filepath.Join(show, "tvshow.nfo")); err != nil {
			about := "Events of " + l.Name + "."
			if f.shown != l.Name {
				about = l.Name + ": " + f.shown + "."
			}
			write(filepath.Join(show, "tvshow.nfo"), sportNFO{XMLName: xml.Name{Local: "tvshow"}, Title: f.shown, Plot: about, Genres: genres, Studio: l.Name, Locked: true, IDs: []uniqueID{{"sportarr", true, l.ID + " " + f.shown}}}.bytes())
		}
		if _, err := os.Stat(filepath.Join(show, "poster.jpg")); err != nil {
			b, _ := s.showPicture(ctx, e, l, f.shown)
			write(filepath.Join(show, "poster.jpg"), b)
		}
	}
}

func longDay(d string) string {
	t, err := time.Parse(day, d)
	if err != nil {
		return d
	}
	return t.Format("Monday, January 2, 2006")
}

// ownPicture is one that a person added, or nil.
func (s *Service) ownPicture(ctx context.Context, id string) []byte {
	var b []byte
	s.db.QueryRowContext(ctx, "SELECT data FROM sport_pictures WHERE id=?", id).Scan(&b)
	return b
}

// fetched downloads a picture once and keeps it.
func (s *Service) fetched(ctx context.Context, address string) ([]byte, error) {
	if address == "" {
		return nil, ErrNotFound
	}
	sum := sha256.Sum256([]byte(address))
	dir := filepath.Join(s.art, "sports")
	path := filepath.Join(dir, hex.EncodeToString(sum[:16]))
	if b, err := os.ReadFile(path); err == nil {
		if len(b) == 0 { // it wasn't there the last time
			if i, err := os.Stat(path); err == nil && i.ModTime().After(time.Now().Add(-24*time.Hour)) {
				return nil, ErrNotFound
			}
		} else {
			return b, nil
		}
	}
	c, err := s.schedules()
	if err != nil {
		return nil, err
	}
	b, err := c.Picture(ctx, address)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || !sports.Readable(b) {
		b = nil
	}
	if err := os.MkdirAll(dir, 0o700); err == nil {
		files.Write(path, b)
	}
	if b == nil {
		return nil, ErrNotFound
	}
	return b, nil
}

// eventPicture finds the best picture there is: a person's own, the event's, its program's logo, its league's logo.
func (s *Service) eventPicture(ctx context.Context, e *SportEvent, kind, label string) ([]byte, error) {
	w, h := 1000, 1500
	if kind != "poster" {
		w, h = 1280, 720
	}
	if b := s.ownPicture(ctx, e.ID); b != nil && kind == "poster" {
		return sports.Fill(b, w, h, label)
	}
	list := []string{e.poster, e.thumb}
	switch kind {
	case "thumb":
		list = []string{e.thumb, e.fanart}
	case "fanart":
		list = []string{e.fanart, e.thumb}
	}
	for _, address := range list {
		if b, err := s.fetched(ctx, address); err == nil {
			return sports.Fill(b, w, h, label)
		} else if ctx.Err() != nil {
			return nil, err
		}
	}
	if b := s.ownPicture(ctx, e.ProgramID); b != nil {
		return sports.Logo(b, w, h, label)
	}
	b, err := s.fetched(ctx, e.logo)
	if err != nil {
		return nil, err
	}
	return sports.Logo(b, w, h, label)
}

func (s *Service) showPicture(ctx context.Context, e *SportEvent, l *Following, show string) ([]byte, error) {
	if b := s.ownPicture(ctx, e.ProgramID); b != nil {
		return sports.Logo(b, 1000, 1500, "")
	}
	logo := e.logo
	b, err := s.fetched(ctx, logo)
	if err != nil {
		return s.eventPicture(ctx, e, "poster", "")
	}
	return sports.Logo(b, 1000, 1500, "")
}

// SportPicture is a picture for a page.
func (s *Service) SportPicture(ctx context.Context, id, kind, label string) ([]byte, error) {
	if kind != "poster" && kind != "thumb" && kind != "logo" && kind != "show" { // show: of what the event is part of
		return nil, ErrNotFound
	}
	if kind == "logo" { // of a league or a program
		if b := s.ownPicture(ctx, id); b != nil {
			return b, nil
		}
		var address string
		err := s.db.QueryRowContext(ctx, "SELECT logo FROM sport_leagues WHERE id=?1 OR id=(SELECT league_id FROM sport_programs WHERE id=?1)", id).Scan(&address)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		} else if err != nil {
			return nil, err
		}
		return s.fetched(ctx, address)
	}
	e, err := s.sportEvent(ctx, id)
	if err != nil {
		return nil, err
	}
	if label != "" && !slices.Contains(e.spec.Parts, label) {
		return nil, ErrNotFound
	}
	// Made again only when something about it changed.
	sum := sha256.Sum256(fmt.Appendf(nil, "%s|%s|%s|%s|%s|%s|%d", kind, label, e.poster, e.thumb, e.logo, e.ProgramID, len(s.ownPicture(ctx, id))+len(s.ownPicture(ctx, e.ProgramID))))
	path := filepath.Join(s.art, "sports", "made-"+hex.EncodeToString(sum[:16]))
	if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
		return b, nil
	}
	var b []byte
	if kind == "show" {
		b, err = s.showPicture(ctx, e, nil, "")
	} else {
		b, err = s.eventPicture(ctx, e, kind, label)
	}
	if err != nil {
		return nil, err
	}
	if b, err = sports.Shrink(b, map[string]int{"poster": 500, "show": 500, "thumb": 640}[kind]); err != nil {
		return nil, err
	}
	files.Write(path, b)
	return b, nil
}

const ownPictureMost = 10 << 20

// SetSportPicture keeps a person's own poster for an event or logo for a program. Without data it's taken away.
func (s *Service) SetSportPicture(ctx context.Context, actor, id string, data []byte) error {
	var name string
	event := true
	err := s.db.QueryRowContext(ctx, "SELECT name FROM sport_events WHERE id=?", id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		event = false
		err = s.db.QueryRowContext(ctx, "SELECT name FROM sport_programs WHERE id=?", id).Scan(&name)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if len(data) == 0 {
		if _, err := s.db.ExecContext(ctx, "DELETE FROM sport_pictures WHERE id=?", id); err != nil {
			return err
		}
	} else {
		if len(data) > ownPictureMost || !sports.Readable(data) {
			return &Stop{"Choose a JPEG or PNG picture of up to 10 MB."}
		}
		if _, err := s.db.ExecContext(ctx, "INSERT INTO sport_pictures VALUES(?,?) ON CONFLICT DO UPDATE SET data=excluded.data", id, bytes.Clone(data)); err != nil {
			return err
		}
	}
	if err := addEvent(ctx, s.db, id, actor, "sport.picture", name); err != nil {
		return err
	}
	s.hub.Publish(SportTopic)
	if event {
		return s.reshape(ctx, id)
	}
	return nil
}
