package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"cachearr/internal/remote"
)

// Task is how a job that comes back by itself is doing, for the Tasks page.
type Task struct {
	Running bool          `json:"running"`
	At      int64         `json:"at"`    // when it last finished
	State   string        `json:"state"` // ok or error, or empty before the first time
	Text    string        `json:"text"`
	Page    string        `json:"page,omitempty"` // where a problem can be put right
	Next    int64         `json:"next"`
	Every   time.Duration `json:"-"`
}

// outcome is what a job says about its own run.
type outcome struct {
	mu         sync.Mutex
	text, page string
	bad, quiet bool
}

type outcomeKey struct{}

func (o *outcome) set(text, page string, bad bool) {
	if o != nil {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.text, o.page, o.bad = text, page, bad
	}
}

func from(ctx context.Context) *outcome {
	o, _ := ctx.Value(outcomeKey{}).(*outcome)
	return o
}

// Say records what a job did, in a few words.
func Say(ctx context.Context, text string) { from(ctx).set(text, "", false) }

// Trouble records what went wrong, and the page where a person can put it right.
func Trouble(ctx context.Context, text, page string) { from(ctx).set(text, page, true) }

// Quiet keeps the result of the time before, because there was nothing to do yet.
func Quiet(ctx context.Context) {
	if o := from(ctx); o != nil {
		o.mu.Lock()
		o.quiet = true
		o.mu.Unlock()
	}
}

// Now says whether a person asked for this run, so it shouldn't wait for what's due.
func Now(p json.RawMessage) bool {
	var a struct{ Now bool }
	return json.Unmarshal(p, &a) == nil && a.Now
}

const asked = ".now"

// RunNow starts a recurring job right away, unless it's busy already.
func (q *Queue) RunNow(ctx context.Context, typ string) error {
	all, err := q.Tasks(ctx)
	if err != nil || all[typ].Running {
		return err
	}
	err = q.Add(ctx, Job{Type: typ, Key: typ + asked, Payload: map[string]bool{"now": true}, Priority: 20, MaxAttempts: 1})
	q.changed(typ)
	return err
}

func (q *Queue) recurs(typ string) bool {
	for _, r := range q.repeat {
		if r.job.Type == typ {
			return true
		}
	}
	return false
}

func (q *Queue) changed(typ string) {
	if q.Changed != nil && q.recurs(typ) {
		q.Changed()
	}
}

// record keeps how a run went.
func (q *Queue) record(ctx context.Context, typ string, o *outcome, failed error) error {
	if !q.recurs(typ) {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	state, text := "ok", o.text
	if o.bad {
		state = "error"
	}
	if text == "" {
		text = "Done"
	}
	var out *remote.Outage
	switch {
	case errors.As(failed, &out):
		state, text = "error", out.Message
	case failed != nil:
		state, text = "error", "Something went wrong. Cachearr's log has the details."
	case o.quiet:
		return nil
	}
	_, err := q.db.ExecContext(ctx, "INSERT INTO tasks(type,at,state,text,page) VALUES(?,?,?,?,?) ON CONFLICT DO UPDATE SET at=excluded.at,state=excluded.state,text=excluded.text,page=excluded.page",
		typ, time.Now().Unix(), state, text, o.page)
	return err
}

// Next is when a job of this type runs, or 0 if it's running or none is planned.
func (q *Queue) Next(ctx context.Context, typ string) (int64, error) {
	var at, busy int64
	err := q.db.QueryRowContext(ctx, "SELECT COALESCE(MIN(CASE WHEN status='queued' THEN run_at END),0)/1000,COALESCE(SUM(status='running'),0) FROM jobs WHERE type=? AND status IN ('queued','running')", typ).Scan(&at, &busy)
	if err != nil || busy > 0 {
		return 0, err
	}
	if at > 0 {
		return at, nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.due[typ], nil
}

// Tasks returns every recurring job by its type.
func (q *Queue) Tasks(ctx context.Context) (map[string]Task, error) {
	rows, err := q.db.QueryContext(ctx, "SELECT type,at,state,text,page,0 FROM tasks UNION ALL SELECT type,0,'','','',1 FROM jobs WHERE status IN ('queued','running') AND dedupe_key=type||?", asked)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	kept := map[string]Task{}
	for rows.Next() {
		var typ string
		var x Task
		if err := rows.Scan(&typ, &x.At, &x.State, &x.Text, &x.Page, &x.Running); err != nil {
			return nil, err
		}
		if x.Running { // a person asked for it, and it may not have begun
			t := kept[typ]
			t.Running = true
			kept[typ] = t
			continue
		}
		x.Running = kept[typ].Running
		kept[typ] = x
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// What's in memory comes second, so a result never appears before the run it's from.
	q.mu.Lock()
	defer q.mu.Unlock()
	out := map[string]Task{}
	for _, r := range q.repeat { // others are from another version
		t := kept[r.job.Type]
		t.Running = t.Running || q.running[r.job.Type] > 0
		t.Next, t.Every = q.due[r.job.Type], r.every()
		out[r.job.Type] = t
	}
	return out, nil
}
