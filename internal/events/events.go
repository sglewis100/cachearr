// Package events keeps the append-only history.
package events

import (
	"context"
	"database/sql"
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
	Part        string `json:"-"` // which of a show's episodes it's about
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
	COALESCE(NULLIF(actor_name,''),(SELECT name FROM users WHERE username=actor AND created_at<=at),''),
	COALESCE(NULLIF(subject_name,''),(SELECT name FROM users WHERE action LIKE 'user.%' AND username=subject AND created_at<=at),'')`

// For returns one title's latest events, newest first.
func For(ctx context.Context, d *sql.DB, ref string, limit int) ([]Event, error) {
	return query(ctx, d, "SELECT "+columns+" FROM events WHERE ref=? AND ref<>'' ORDER BY id DESC LIMIT ?", ref, limit)
}

// List returns up to limit events older than before (0 means newest).
func List(ctx context.Context, d *sql.DB, before int64, limit int) ([]Event, error) {
	return query(ctx, d, "SELECT "+columns+" FROM events WHERE ?=0 OR id<? ORDER BY id DESC LIMIT ?", before, before, limit)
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
		if err := rows.Scan(&e.ID, &e.At, &e.Actor, &e.Action, &e.Subject, &e.Detail, &e.Part, &e.ActorName, &e.SubjectName); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
