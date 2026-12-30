// Package db opens the database and brings its layout up to date.
package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var files embed.FS

// Open opens the SQLite file at path, creating it if needed, and applies any missing migrations.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	// Create the file first so it is private from the start.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	f.Close()
	q := url.Values{"_txlock": {"immediate"}, "_pragma": {"foreign_keys(1)", "busy_timeout(60000)", "journal_mode(WAL)", "synchronous(NORMAL)", "temp_store(MEMORY)"}}
	d, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}).String())
	if err != nil {
		return nil, err
	}
	// One can write at a time, and on a busy disk the others may wait for a while. There have to be enough
	// left for pages to be read meanwhile.
	d.SetMaxOpenConns(12)
	list, err := migrations(files)
	if err == nil {
		err = migrate(ctx, d, path, list)
	}
	if err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

// Latest is the newest layout this version knows.
func Latest() int {
	list, _ := migrations(files)
	return len(list)
}

type migration struct{ name, sql string }

func migrations(f fs.FS) ([]migration, error) {
	names, err := fs.Glob(f, "migrations/*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	out := make([]migration, len(names))
	for i, n := range names {
		b, err := fs.ReadFile(f, n)
		if err != nil {
			return nil, err
		}
		out[i] = migration{filepath.Base(n), string(b)}
	}
	return out, nil
}

func migrate(ctx context.Context, d *sql.DB, path string, list []migration) error {
	var have int
	if err := d.QueryRowContext(ctx, "PRAGMA user_version").Scan(&have); err != nil {
		return fmt.Errorf("read database version: %w", err)
	}
	if have > len(list) {
		return fmt.Errorf("this database was made by a newer version of Cachearr (layout %d, this version knows %d)", have, len(list))
	}
	if have > 0 && have < len(list) {
		// One backup per upgrade: a failed upgrade changes nothing, so a retry may replace it.
		backup := fmt.Sprintf("%s.before-%d.bak", path, len(list))
		part := backup + ".part"
		if err := os.Remove(part); err != nil && !os.IsNotExist(err) {
			return err
		}
		if _, err := d.ExecContext(ctx, "VACUUM INTO '"+strings.ReplaceAll(part, "'", "''")+"'"); err != nil {
			return fmt.Errorf("back up database before upgrade: %w", err)
		}
		if err := os.Chmod(part, 0o600); err != nil {
			return err
		}
		if err := os.Rename(part, backup); err != nil {
			return err
		}
	}
	for i := have; i < len(list); i++ {
		tx, err := d.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, list[i].sql); err == nil {
			_, err = tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1))
		}
		if err != nil {
			tx.Rollback()
			return fmt.Errorf("database upgrade %s: %w", list[i].name, err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
