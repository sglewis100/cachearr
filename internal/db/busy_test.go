package db

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// While one writes, on a disk that's slow, the others wait for it. Pages have to load all the same.
func TestReadingWhileOthersWaitToWrite(t *testing.T) {
	d, err := Open(t.Context(), filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	tx, err := d.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var wait sync.WaitGroup
	errs := make([]error, 7)
	for n := range errs {
		wait.Go(func() {
			_, errs[n] = d.ExecContext(t.Context(), "INSERT INTO settings VALUES(?,'')", string(rune('a'+n)))
		})
	}
	time.Sleep(200 * time.Millisecond)
	ctx, stop := context.WithTimeout(t.Context(), 2*time.Second)
	defer stop()
	var n int
	if err := d.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&n); err != nil {
		t.Error("a page couldn't be read:", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	wait.Wait()
	for _, err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
}
