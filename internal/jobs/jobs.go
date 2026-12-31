// Package jobs is a persistent queue. Jobs survive restarts and retry with growing delays.
package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

type Handler func(ctx context.Context, payload json.RawMessage) error

type Job struct {
	Type        string
	Payload     any
	Key         string // at most one queued job per key
	Priority    int
	MaxAttempts int // default 3
	Delay       time.Duration
}

type recurring struct {
	job   Job
	every func() time.Duration
}

type Queue struct {
	db       *sql.DB
	log      *slog.Logger
	handlers map[string]Handler
	repeat   []recurring
	wake     chan struct{}
	Poll     time.Duration
	Backoff  func(attempt int) time.Duration
	Timeout  time.Duration
	Changed  func() // a recurring job started or finished

	mu      sync.Mutex
	running map[string]int
	due     map[string]int64
	retimed chan struct{} // closed when intervals change
}

func New(db *sql.DB, log *slog.Logger) *Queue {
	return &Queue{db: db, log: log, handlers: map[string]Handler{}, running: map[string]int{}, due: map[string]int64{}, retimed: make(chan struct{}), wake: make(chan struct{}, 1), Poll: 2 * time.Second, Timeout: 2 * time.Minute,
		Backoff: func(n int) time.Duration { return min(time.Duration(1<<min(n, 10))*15*time.Second, time.Hour) }}
}

// Handle and Every must be called before Run.
func (q *Queue) Handle(typ string, h Handler) { q.handlers[typ] = h }

// Every queues the job at start and then at each interval.
func (q *Queue) Every(d time.Duration, j Job) { q.EverySo(func() time.Duration { return d }, j) }

// EverySo is the same, for an interval that can change. After a change, call Retime.
func (q *Queue) EverySo(d func() time.Duration, j Job) { q.repeat = append(q.repeat, recurring{j, d}) }

// Retime lets recurring jobs follow their new intervals, counted from when each was last queued.
func (q *Queue) Retime() {
	q.mu.Lock()
	defer q.mu.Unlock()
	close(q.retimed)
	q.retimed = make(chan struct{})
}

func (q *Queue) Add(ctx context.Context, j Job) error {
	if j.Payload == nil {
		j.Payload = struct{}{}
	}
	p, err := json.Marshal(j.Payload)
	if err != nil {
		return err
	}
	if j.MaxAttempts == 0 {
		j.MaxAttempts = 3
	}
	var key any
	if j.Key != "" {
		key = j.Key
	}
	now := time.Now()
	_, err = q.db.ExecContext(ctx, `INSERT INTO jobs(type,payload,dedupe_key,priority,max_attempts,run_at,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, j.Type, string(p), key, j.Priority, j.MaxAttempts, now.Add(j.Delay).UnixMilli(), now.UnixMilli(), now.UnixMilli())
	if err == nil {
		select {
		case q.wake <- struct{}{}:
		default:
		}
	}
	return err
}

// Run works through the queue until ctx ends, then waits for running jobs to stop.
func (q *Queue) Run(ctx context.Context, workers int) error {
	if err := q.recover(ctx); err != nil {
		return err
	}
	var wg sync.WaitGroup
	for _, r := range q.repeat {
		wg.Go(func() {
			for last := time.Now(); ; {
				if err := q.Add(ctx, r.job); err != nil && ctx.Err() == nil {
					q.log.Error("could not queue job", "type", r.job.Type, "error", err)
				}
				for waiting := true; waiting; {
					next := last.Add(r.every())
					q.mu.Lock()
					q.due[r.job.Type] = next.Unix()
					retimed := q.retimed
					q.mu.Unlock()
					select {
					case <-ctx.Done():
						return
					case <-retimed:
					case <-time.After(time.Until(next)):
						// A computer that slept doesn't make up for what it missed.
						if last, waiting = next, false; time.Since(next) > r.every() {
							last = time.Now()
						}
					}
				}
			}
		})
	}
	for range workers {
		wg.Go(func() {
			for ctx.Err() == nil {
				found, err := q.next(ctx)
				if err != nil && ctx.Err() == nil {
					q.log.Error("job queue", "error", err)
				}
				if found && err == nil {
					continue
				}
				select {
				case <-ctx.Done():
				case <-q.wake:
				case <-time.After(q.Poll):
				}
			}
		})
	}
	wg.Wait()
	return nil
}

// recover handles jobs that were running when the app last stopped. The interrupted try counts,
// so a job that crashes the app can't do so forever.
func (q *Queue) recover(ctx context.Context) error {
	now := time.Now().UnixMilli()
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	const failed = `UPDATE jobs SET status='failed', last_error='interrupted by a restart', updated_at=? WHERE status='running' AND `
	if _, err := tx.ExecContext(ctx, failed+"attempts >= max_attempts", now); err != nil {
		return err
	}
	// If the same work is already queued again, the queued copy is enough.
	if _, err := tx.ExecContext(ctx, failed+"dedupe_key IN (SELECT dedupe_key FROM jobs WHERE status='queued' AND dedupe_key IS NOT NULL)", now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE OR IGNORE jobs SET status='queued', run_at=?, updated_at=? WHERE status='running'`, now, now); err != nil {
		return err
	}
	// Anything still marked running is a duplicate of a job just put back.
	if _, err := tx.ExecContext(ctx, failed+"1=1", now); err != nil {
		return err
	}
	return tx.Commit()
}

func (q *Queue) next(ctx context.Context) (bool, error) {
	var id int64
	var typ, payload string
	var attempts, limit int
	now := time.Now().UnixMilli()
	err := q.db.QueryRowContext(ctx, `UPDATE jobs SET status='running', attempts=attempts+1, updated_at=?
		WHERE id=(SELECT id FROM jobs WHERE status='queued' AND run_at<=? ORDER BY priority DESC, run_at, id LIMIT 1)
		RETURNING id,type,payload,attempts,max_attempts`, now, now).Scan(&id, &typ, &payload, &attempts, &limit)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	q.count(typ, 1)
	defer q.count(typ, -1)
	o := &outcome{}
	jobErr := q.run(context.WithValue(ctx, outcomeKey{}, o), typ, json.RawMessage(payload))
	// Record the result even if the app is shutting down.
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 90*time.Second)
	defer cancel()
	stamp := time.Now()
	if jobErr == nil || ctx.Err() == nil {
		if err := q.record(save, typ, o, jobErr); err != nil {
			q.log.Error("could not keep how a task went", "type", typ, "error", err)
		}
	}
	switch {
	case jobErr == nil:
		_, err = q.db.ExecContext(save, "UPDATE jobs SET status='done', last_error='', updated_at=? WHERE id=?", stamp.UnixMilli(), id)
	case ctx.Err() != nil:
		return true, nil // stopped by shutdown: left as running, and put back at the next start
	default:
		q.log.Warn("job failed", "type", typ, "attempt", attempts, "error", jobErr)
		if attempts < limit {
			_, err = q.db.ExecContext(save, "UPDATE OR IGNORE jobs SET status='queued', run_at=?, last_error=?, updated_at=? WHERE id=?",
				stamp.Add(q.Backoff(attempts)).UnixMilli(), jobErr.Error(), stamp.UnixMilli(), id)
			if err != nil {
				return true, err
			}
		}
		// Reached when out of tries, or when the same work was queued again meanwhile.
		_, err = q.db.ExecContext(save, "UPDATE jobs SET status='failed', last_error=?, updated_at=? WHERE id=? AND status='running'", jobErr.Error(), stamp.UnixMilli(), id)
	}
	return true, err
}

func (q *Queue) count(typ string, by int) {
	q.mu.Lock()
	q.running[typ] += by
	q.mu.Unlock()
	q.changed(typ)
}

func (q *Queue) run(ctx context.Context, typ string, payload json.RawMessage) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("job crashed: %v", p)
		}
	}()
	h, ok := q.handlers[typ]
	if !ok {
		return fmt.Errorf("no handler for job type %q", typ)
	}
	ctx, cancel := context.WithTimeout(ctx, q.Timeout)
	defer cancel()
	return h(ctx, payload)
}

// Prune removes finished jobs older than age.
func (q *Queue) Prune(ctx context.Context, age time.Duration) error {
	_, err := q.db.ExecContext(ctx, "DELETE FROM jobs WHERE status IN ('done','failed') AND updated_at<?", time.Now().Add(-age).UnixMilli())
	return err
}
