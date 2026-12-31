package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"cachearr/internal/db"
)

func setup(t *testing.T) (*sql.DB, *Queue) {
	d, err := db.Open(t.Context(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d, fresh(d)
}

func fresh(d *sql.DB) *Queue {
	q := New(d, slog.New(slog.DiscardHandler))
	q.Poll = 5 * time.Millisecond
	q.Backoff = func(int) time.Duration { return time.Millisecond }
	return q
}

func start(t *testing.T, q *Queue) (stop func()) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- q.Run(ctx, 3) }()
	return func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatal("timed out: " + what)
}

func count(d *sql.DB, status string) (n int) {
	d.QueryRow("SELECT COUNT(*) FROM jobs WHERE status=?", status).Scan(&n)
	return
}

func TestEachJobRunsOnceAndFailuresRetry(t *testing.T) {
	d, q := setup(t)
	var ran, bad, crash atomic.Int32
	q.Handle("ok", func(context.Context, json.RawMessage) error { ran.Add(1); return nil })
	q.Handle("bad", func(context.Context, json.RawMessage) error { bad.Add(1); return errors.New("no") })
	q.Handle("crash", func(context.Context, json.RawMessage) error { crash.Add(1); panic("boom") })
	for range 40 {
		if err := q.Add(t.Context(), Job{Type: "ok"}); err != nil {
			t.Fatal(err)
		}
	}
	q.Add(t.Context(), Job{Type: "bad"})
	q.Add(t.Context(), Job{Type: "crash", MaxAttempts: 2})
	q.Add(t.Context(), Job{Type: "nobody", MaxAttempts: 1})
	stop := start(t, q)
	eventually(t, "all finished", func() bool { return count(d, "done") == 40 && count(d, "failed") == 3 })
	stop()
	if ran.Load() != 40 || bad.Load() != 3 || crash.Load() != 2 {
		t.Errorf("ran %d, bad %d, crash %d", ran.Load(), bad.Load(), crash.Load())
	}
}

func TestSameKeyQueuesOnce(t *testing.T) {
	d, q := setup(t)
	for range 3 {
		if err := q.Add(t.Context(), Job{Type: "x", Key: "k"}); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(d, "queued"); n != 1 {
		t.Errorf("%d queued", n)
	}
}

func TestRestartResumesWork(t *testing.T) {
	d, q := setup(t)
	began := make(chan struct{})
	q.Handle("long", func(ctx context.Context, _ json.RawMessage) error { close(began); <-ctx.Done(); return ctx.Err() })
	q.Add(t.Context(), Job{Type: "long", Key: "k", Payload: map[string]int{"n": 7}})
	stop := start(t, q)
	<-began
	stop()
	if count(d, "running") != 1 {
		t.Fatal("an interrupted job should stay marked as running until the next start")
	}
	q2 := fresh(d)
	got := make(chan string, 1)
	q2.Handle("long", func(_ context.Context, p json.RawMessage) error { got <- string(p); return nil })
	stop = start(t, q2)
	defer stop()
	select {
	case p := <-got:
		if p != `{"n":7}` {
			t.Errorf("payload %s", p)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("not resumed")
	}
	eventually(t, "done", func() bool { return count(d, "done") == 1 })
}

func TestRestartEdgeCases(t *testing.T) {
	d, q := setup(t)
	// Worn out; duplicate of a queued job; two interrupted with one key.
	for _, r := range [][]any{{"running", 3, nil}, {"running", 1, "a"}, {"queued", 0, "a"}, {"running", 1, "b"}, {"running", 1, "b"}} {
		if _, err := d.Exec("INSERT INTO jobs(type,status,attempts,dedupe_key,run_at,created_at,updated_at) VALUES('x',?,?,?,0,0,0)", r...); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if a, b, c := count(d, "queued"), count(d, "running"), count(d, "failed"); a != 2 || b != 0 || c != 3 {
		t.Errorf("queued %d, running %d, failed %d", a, b, c)
	}
}

func TestRecurring(t *testing.T) {
	_, q := setup(t)
	var n atomic.Int32
	q.Handle("tick", func(context.Context, json.RawMessage) error { n.Add(1); return nil })
	q.Every(10*time.Millisecond, Job{Type: "tick", Key: "tick"})
	stop := start(t, q)
	defer stop()
	eventually(t, "repeats", func() bool { return n.Load() >= 3 })
}

func TestRetime(t *testing.T) {
	_, q := setup(t)
	var n atomic.Int32
	var every atomic.Int64
	every.Store(int64(time.Hour))
	q.Handle("tick", func(context.Context, json.RawMessage) error { n.Add(1); return nil })
	q.EverySo(func() time.Duration { return time.Duration(every.Load()) }, Job{Type: "tick", Key: "tick"})
	stop := start(t, q)
	defer stop()
	eventually(t, "runs at the start", func() bool { return n.Load() == 1 })
	every.Store(int64(10 * time.Millisecond))
	q.Retime()
	eventually(t, "follows the new interval", func() bool { return n.Load() >= 3 })
}

func TestTasks(t *testing.T) {
	d, q := setup(t)
	turn, hold := make(chan func(context.Context) error, 9), make(chan bool)
	q.Handle("often", func(ctx context.Context, p json.RawMessage) error { return (<-turn)(ctx) })
	q.Every(time.Hour, Job{Type: "often", Key: "often", MaxAttempts: 1})
	defer start(t, q)()
	wait := func(ok func(Task) bool) Task {
		t.Helper()
		var x Task
		for range 400 {
			all, err := q.Tasks(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if x = all["often"]; ok(x) {
				return x
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("%+v", x)
		return x
	}
	turn <- func(ctx context.Context) error { Say(ctx, "2 files read"); return nil }
	x := wait(func(x Task) bool { return x.Text == "2 files read" && !x.Running })
	if x.State != "ok" || x.At == 0 || x.Next < time.Now().Add(50*time.Minute).Unix() {
		t.Errorf("%+v", x)
	}
	again := func(do func(context.Context) error) {
		if err := q.RunNow(t.Context(), "often"); err != nil {
			t.Fatal(err)
		}
		turn <- do
	}
	again(func(ctx context.Context) error { <-hold; Trouble(ctx, "It's down.", "/there"); return nil })
	wait(func(x Task) bool { return x.Running })
	if err := q.RunNow(t.Context(), "often"); err != nil { // it's on already
		t.Fatal(err)
	}
	var n int
	if d.QueryRow("SELECT COUNT(*) FROM jobs").Scan(&n); n != 2 {
		t.Error(n, "jobs")
	}
	hold <- true
	if x = wait(func(x Task) bool { return x.Text == "It's down." && !x.Running }); x.State != "error" || x.Page != "/there" {
		t.Errorf("%+v", x)
	}
	again(func(ctx context.Context) error { Quiet(ctx); return nil })
	wait(func(x Task) bool { return !x.Running && x.Text == "It's down." })
	again(func(context.Context) error { return errors.New("secret detail") })
	if x = wait(func(x Task) bool { return !x.Running && x.Text != "It's down." }); x.State != "error" || x.Text != "Something went wrong. Cachearr's log has the details." {
		t.Errorf("%+v", x)
	}
}
