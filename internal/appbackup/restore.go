package appbackup

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cachearr/internal/db"
	"cachearr/internal/library"
	"cachearr/internal/remote"

	_ "modernc.org/sqlite"
)

const ready = "restore.ready"

// Upload keeps a backup file that a person sent, and says what it is.
func (s *Service) Upload(ctx context.Context, r io.Reader) (*Header, error) {
	if !s.restoring.TryLock() {
		return nil, &library.Stop{Message: "A backup is being restored already."}
	}
	defer s.restoring.Unlock()
	path := s.path("restore.upload")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	_, err = io.Copy(f, r)
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(path)
		return nil, &library.Stop{Message: "The file didn't arrive completely. Check that Cachearr's data folder has free space, then try again."}
	}
	if f, err = os.Open(path); err != nil {
		return nil, err
	}
	defer f.Close()
	h, _, err := readHeader(f)
	if err != nil {
		os.Remove(path)
		return nil, &library.Stop{Message: err.Error()}
	}
	h.Lock, h.Salt, h.Check = nil, nil, nil
	return h, nil
}

// Open reads a backup from a place, to download it.
func (s *Service) Open(ctx context.Context, place, name string) (io.ReadCloser, error) {
	if err := s.check(name); err != nil {
		return nil, err
	}
	to, err := s.store(ctx, place)
	if err != nil {
		return nil, err
	}
	return to.Get(ctx, name)
}

type Pick struct {
	Place    string `json:"place"` // empty for the file that was uploaded
	Name     string `json:"name"`
	Password string `json:"password"`
}

type mark struct {
	By string `json:"by"`
	At int64  `json:"at"` // when the backup was made
}

// Restore checks a backup completely, sets it ready, and starts Cachearr again to put it in place.
func (s *Service) Restore(ctx context.Context, actor string, p Pick) error {
	if !s.restoring.TryLock() {
		return &library.Stop{Message: "A backup is being restored already."}
	}
	defer s.restoring.Unlock()
	var in io.ReadCloser
	var err error
	if p.Place == "" {
		if in, err = os.Open(s.path("restore.upload")); err != nil {
			return &library.Stop{Message: "Choose a backup file first."}
		}
	} else if in, err = s.Open(ctx, p.Place, p.Name); err != nil {
		return stopped(err)
	}
	defer in.Close()
	dir := s.path("restore.tmp")
	defer os.RemoveAll(dir)
	if err := errors.Join(os.RemoveAll(dir), os.Mkdir(dir, 0o700)); err != nil {
		return err
	}
	h, err := unpack(in, p.Password, dir)
	if err != nil {
		return stopped(err)
	}
	if err := s.approve(ctx, h, dir); err != nil {
		return err
	}
	b, _ := json.Marshal(mark{actor, h.At})
	if err := os.WriteFile(filepath.Join(dir, "by.json"), b, 0o600); err != nil {
		return err
	}
	// From here on it's restored at the next start, whatever happens.
	if err := errors.Join(os.RemoveAll(s.path(ready)), os.Rename(dir, s.path(ready))); err != nil {
		return err
	}
	os.Remove(s.path("restore.upload"))
	s.log.Info("restoring a backup", "made", time.Unix(h.At, 0).UTC(), "by", actor)
	time.AfterFunc(500*time.Millisecond, s.Restart) // after the reply has been sent
	return nil
}

func stopped(err error) error {
	var o *remote.Outage
	if errors.As(err, &o) {
		return &library.Stop{Message: o.Message}
	}
	for _, x := range []error{ErrPassword, ErrDamaged, ErrNotOurs} {
		if errors.Is(err, x) {
			return &library.Stop{Message: x.Error()}
		}
	}
	return err
}

// approve makes sure this version can run on what was in the backup.
func (s *Service) approve(ctx context.Context, h *Header, dir string) error {
	damaged := &library.Stop{Message: ErrDamaged.Error()}
	raw, err := os.ReadFile(filepath.Join(dir, kyFile))
	if err != nil {
		return err
	}
	if k, err := hex.DecodeString(strings.TrimSpace(string(raw))); err != nil || len(k) != 32 {
		return damaged
	}
	d, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: filepath.Join(dir, dbFile), RawQuery: "_pragma=journal_mode(DELETE)"}).String())
	if err != nil {
		return err
	}
	defer d.Close()
	d.SetMaxOpenConns(1)
	var layout, users int
	if err := d.QueryRowContext(ctx, "PRAGMA user_version").Scan(&layout); err != nil || layout == 0 {
		return damaged
	}
	if layout > db.Latest() {
		return &library.Stop{Message: fmt.Sprintf("This backup was made by Cachearr %s, which is newer than this one (%s). Update Cachearr first, then restore it.", h.Version, s.version)}
	}
	var fine string
	if err := d.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&fine); err != nil || fine != "ok" {
		return damaged
	}
	if err := d.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&users); err != nil || users == 0 {
		return damaged
	}
	// Whoever was signed in back then has to sign in again.
	if _, err := d.ExecContext(ctx, "DELETE FROM sessions"); err != nil {
		return err
	}
	return d.Close()
}

// Restored is a backup that was just put in place.
type Restored struct {
	By string
	At time.Time
}

// Apply puts a restored backup in place before the database is opened. What it replaces is kept.
// If it's interrupted, the next start finishes it.
func Apply(data string) (*Restored, error) {
	dir := filepath.Join(data, ready)
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	for _, name := range []string{dbFile, kyFile} {
		from, to := filepath.Join(dir, name), filepath.Join(data, name)
		if _, err := os.Stat(from); errors.Is(err, os.ErrNotExist) {
			continue // done before it was interrupted
		} else if err != nil {
			return nil, err
		}
		// SQLite keeps recent changes beside the file, so they go along with the old one.
		for _, end := range []string{"-wal", "-shm", ""} {
			if name != dbFile && end != "" {
				continue
			}
			old := to + ".before-restore.bak" + end
			if err := os.Rename(to+end, old); errors.Is(err, os.ErrNotExist) {
				if end != "" {
					os.Remove(old) // from an earlier restore
				}
			} else if err != nil {
				return nil, err
			}
		}
		if err := os.Rename(from, to); err != nil {
			return nil, err
		}
	}
	var m mark
	if b, err := os.ReadFile(filepath.Join(dir, "by.json")); err == nil {
		json.Unmarshal(b, &m)
	}
	return &Restored{m.By, time.Unix(m.At, 0)}, os.RemoveAll(dir)
}
