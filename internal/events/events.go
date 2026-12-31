// Package events keeps the append-only history.
package events

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

const System = "Cachearr"

type Event struct {
	ID      int64  `json:"id"`
	At      int64  `json:"at"`
	Actor   string `json:"actor"`
	Action  string `json:"action"`
	Subject string `json:"subject"`
	Detail  string `json:"detail"`
	// The people's own names, if known. Actor, and Subject for user events, are usernames.
	ActorName   string `json:"actorName,omitempty"`
	SubjectName string `json:"subjectName,omitempty"`
	// Where the interface can link to: the ids of these people, and of the title as "movies/ID" or
	// "shows/ID". Empty for those that are gone.
	ActorID   string `json:"actorId,omitempty"`
	SubjectID string `json:"subjectId,omitempty"`
	Title     string `json:"title,omitempty"`
	// The one episode it's about as "1x2", or "1x0" for several of a season.
	Episode string `json:"episode,omitempty"`
	Part    string `json:"-"` // all of them
}

// Place sums up the episodes something is about in one address: an episode as "1x2", the season of several
// as "1x0", or nothing if there's no such place.
func Place(part string) string {
	list := strings.Fields(part)
	if len(list) == 0 {
		return ""
	}
	season, number, ok := strings.Cut(list[0], "x")
	if !ok {
		return ""
	}
	for _, x := range list[1:] {
		s, n, _ := strings.Cut(x, "x")
		if s != season {
			return ""
		} else if n != number {
			number = "0"
		}
	}
	return season + "x" + number
}

type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// Add records an event. Pass the transaction making the change so both succeed or neither does.
func Add(ctx context.Context, x execer, actor, action, subject, detail string) error {
	return AddFor(ctx, x, "", actor, action, subject, detail)
}

// AddFor records an event that also belongs in one title's own history.
func AddFor(ctx context.Context, x execer, ref, actor, action, subject, detail string) error {
	return AddAbout(ctx, x, ref, "", actor, action, subject, detail)
}

// AddAbout records an event about only part of a title, such as some of a show's episodes.
func AddAbout(ctx context.Context, x execer, ref, part, actor, action, subject, detail string) error {
	_, err := x.ExecContext(ctx, `INSERT INTO events(at,actor,action,subject,detail,ref,part,actor_name,subject_name) VALUES(?1,?2,?3,?4,?5,?6,?7,
		COALESCE((SELECT name FROM users WHERE username=?2),''),
		CASE WHEN ?3 LIKE 'user.%' THEN COALESCE((SELECT name FROM users WHERE username=?4),'') ELSE '' END)`, time.Now().Unix(), actor, action, subject, detail, ref, part)
	return err
}

// Entries from before someone gave their name use the one they have now. An earlier person with
// the same username is left alone.
const columns = `id,at,actor,action,subject,detail,part,
	COALESCE(NULLIF(actor_name,''),(SELECT name FROM users WHERE username=actor AND created_at<=at),'') AS who,
	COALESCE(NULLIF(subject_name,''),(SELECT name FROM users WHERE action LIKE 'user.%' AND username=subject AND created_at<=at),'') AS whom,
	COALESCE((SELECT id FROM users WHERE actor<>'` + System + `' AND username=actor AND created_at<=at),'') AS actor_id,
	COALESCE((SELECT id FROM users WHERE action LIKE 'user.%' AND username=subject AND created_at<=at),'') AS subject_id,
	COALESCE((SELECT 'movies/'||id FROM movies WHERE id=ref),(SELECT 'shows/'||id FROM shows WHERE id=ref),(SELECT 'sports/events/'||id FROM sport_events WHERE id=ref),
		(SELECT 'movies/'||m.id FROM requests r JOIN movies m ON m.id=r.title_id WHERE r.id=ref),
		(SELECT 'shows/'||s.id FROM requests r JOIN shows s ON s.id=r.title_id WHERE r.id=ref),
		CASE WHEN action LIKE 'integration.%' THEN ` + servicePage + ` END,'') AS title`

// servicePage is the page of the service that an event's subject names, if it's still there.
const servicePage = `(SELECT 'settings/services'||CASE kind WHEN 'metadata' THEN '/metadata' WHEN 'numbering' THEN '/metadata' WHEN 'ratings' THEN '/metadata'
		WHEN 'indexer' THEN '/indexers' WHEN 'mount' THEN '/mounts' WHEN 'media_server' THEN '/media-servers' WHEN 'subtitles' THEN '/subtitles'
		WHEN 'storage' THEN '/storage' WHEN 'notifier' THEN '/notifications' WHEN 'manager' THEN '/import' ELSE '' END FROM integrations WHERE name=subject)`

// ServicePage returns the page in the settings where a service is, by its name.
func ServicePage(ctx context.Context, x interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, name string) (string, error) {
	var page string
	err := x.QueryRowContext(ctx, "SELECT COALESCE("+servicePage+",'settings/services') FROM (SELECT ? AS subject)", name).Scan(&page)
	return "/" + page, err
}

// For returns one title's latest events, newest first, with those of the requests that led to it.
func For(ctx context.Context, d *sql.DB, ref string, limit int) ([]Event, error) {
	return query(ctx, d, "SELECT "+columns+" FROM events WHERE ref<>'' AND (ref=?1 OR ref IN (SELECT id FROM requests WHERE title_id=?1)) ORDER BY id DESC LIMIT ?2", ref, limit)
}

// List returns up to limit events older than before (0 means newest).
func List(ctx context.Context, d *sql.DB, before int64, limit int) ([]Event, error) {
	return query(ctx, d, "SELECT "+columns+" FROM events WHERE ?=0 OR id<? ORDER BY id DESC LIMIT ?", before, before, limit)
}

// Filter narrows the history down. The zero value is all of it.
type Filter struct {
	Before  int64    `json:"before"` // only entries older than this one
	Actor   string   `json:"actor"`
	Actions []string `json:"actions"`
	From    int64    `json:"from"` // seconds, both included
	To      int64    `json:"to"`
	Words   []Word   `json:"words"` // all of these
}

// Word is something typed in a search. An entry has it if its text does, or if the interface
// describes the entry's action with it, as "signed" does "user.signed_in".
type Word struct {
	Text    string   `json:"text"`
	Actions []string `json:"actions"`
}

var literal = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// Find returns the latest entries that match, newest first.
func Find(ctx context.Context, d *sql.DB, f Filter, limit int) ([]Event, error) {
	q, args := "SELECT * FROM (SELECT "+columns+" FROM events) WHERE 1", []any{}
	add := func(cond string, a ...any) { q += " AND " + cond; args = append(args, a...) }
	in := func(l []string) (string, []any) {
		a := make([]any, len(l))
		for n := range l {
			a[n] = l[n]
		}
		return "action IN (" + strings.TrimSuffix(strings.Repeat("?,", len(l)), ",") + ")", a
	}
	if f.Before > 0 {
		add("id<?", f.Before)
	}
	if f.Actor != "" {
		add("actor=?", f.Actor)
	}
	if f.From > 0 {
		add("at>=?", f.From)
	}
	if f.To > 0 {
		add("at<=?", f.To)
	}
	if len(f.Actions) > 0 {
		c, a := in(f.Actions)
		add(c, a...)
	}
	for _, w := range f.Words {
		c, a := in(w.Actions)
		like := "%" + literal.Replace(w.Text) + "%"
		// "(Deleted)" is how the interface marks people who are gone.
		add(`(actor||' '||who||' '||subject||' '||whom||' '||detail||
			CASE WHEN actor<>'`+System+`' AND actor_id='' OR action LIKE 'user.%' AND action<>'user.deleted' AND subject<>'' AND subject_id='' THEN ' (Deleted)' ELSE '' END LIKE ? ESCAPE '\' OR `+c+")", append([]any{like}, a...)...)
	}
	return query(ctx, d, q+" ORDER BY id DESC LIMIT ?", append(args, limit)...)
}

// Person is someone who appears in the history.
type Person struct {
	Username string `json:"username"`
	Name     string `json:"name"`
	Deleted  bool   `json:"deleted,omitempty"`
}

// People lists everyone who has done something, including those who are gone.
func People(ctx context.Context, d *sql.DB) ([]Person, error) {
	rows, err := d.QueryContext(ctx, `SELECT a.actor,COALESCE((SELECT NULLIF(name,'') FROM users WHERE username=a.actor),(SELECT actor_name FROM events WHERE id=a.last)),
		a.actor<>? AND NOT EXISTS(SELECT 1 FROM users WHERE username=a.actor) FROM
		(SELECT actor,MAX(id) AS last FROM events GROUP BY actor) a ORDER BY a.actor COLLATE NOCASE`, System)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Person{}
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.Username, &p.Name, &p.Deleted); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func query(ctx context.Context, d *sql.DB, q string, args ...any) ([]Event, error) {
	rows, err := d.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.At, &e.Actor, &e.Action, &e.Subject, &e.Detail, &e.Part, &e.ActorName, &e.SubjectName, &e.ActorID, &e.SubjectID, &e.Title); err != nil {
			return nil, err
		}
		if strings.HasPrefix(e.Title, "shows/") {
			e.Episode = Place(e.Part)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
