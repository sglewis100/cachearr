// Package files works with network mounts, which can hang, and with the library's links.
package files

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"cachearr/internal/adapter"
)

var (
	ErrSlow = errors.New("the mount took too long to answer")
	ErrFile = errors.New("the file can't be read properly")
	// A read on a dead mount can't be stopped, so only a few may be stuck at once.
	slots = make(chan struct{}, 16)
)

func try[T any](ctx context.Context, limit time.Duration, f func() (T, error)) (T, error) {
	type result struct {
		v   T
		err error
	}
	var none T
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return none, ErrSlow
	}
	c := make(chan result, 1)
	go func() {
		defer func() { <-slots }()
		v, err := f()
		c <- result{v, err}
	}()
	select {
	case r := <-c:
		return r.v, r.err
	case <-ctx.Done():
		return none, ErrSlow
	}
}

// List returns the names in a folder.
func List(ctx context.Context, dir string) ([]string, error) {
	return try(ctx, 15*time.Second, func() ([]string, error) {
		d, err := os.Open(dir)
		if err != nil {
			return nil, err
		}
		defer d.Close()
		return d.Readdirnames(-1)
	})
}

// Walk lists the files under dir, up to three folders deep, with names relative to dir.
func Walk(ctx context.Context, dir string) ([]adapter.File, error) {
	return try(ctx, 30*time.Second, func() ([]adapter.File, error) {
		var out []adapter.File
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(dir, p)
			if d.IsDir() && strings.Count(rel, string(filepath.Separator)) >= 3 {
				return fs.SkipDir
			}
			if d.Type().IsRegular() {
				i, err := d.Info()
				if err != nil {
					return err
				}
				out = append(out, adapter.File{Name: rel, Size: i.Size()})
			}
			return nil
		})
		return out, err
	})
}

// spots are where Prove reads: the start, two places in between and the end. Those in between are different
// each time, because mounts keep what was read before and would go on serving that from a file that's gone.
func spots(size, length int64) []int64 {
	return []int64{0, rand.Int64N(size - length + 1), rand.Int64N(size - length + 1), size - length}
}

// Prove reads a few parts of a video to show that it can really be streamed.
func Prove(ctx context.Context, path string) error {
	_, err := try(ctx, 60*time.Second, func() (struct{}, error) {
		var none struct{}
		f, err := os.Open(path)
		if err != nil {
			return none, err
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return none, err
		}
		buf := make([]byte, 64<<10)
		if st.Size() < int64(len(buf)) {
			return none, ErrFile
		}
		for n, at := range spots(st.Size(), int64(len(buf))) {
			if _, err := io.ReadFull(io.NewSectionReader(f, at, int64(len(buf))), buf); err != nil {
				return none, err
			}
			if n == 0 && !video(buf) {
				return none, ErrFile
			}
		}
		return none, nil
	})
	return err
}

// video recognizes the start of the common video formats.
func video(b []byte) bool {
	return bytes.HasPrefix(b, []byte{0x1a, 0x45, 0xdf, 0xa3}) || // MKV, WebM
		bytes.Equal(b[4:8], []byte("ftyp")) || bytes.Equal(b[4:8], []byte("moov")) || bytes.Equal(b[4:8], []byte("mdat")) || bytes.Equal(b[4:8], []byte("wide")) || // MP4, MOV
		bytes.HasPrefix(b, []byte("RIFF")) || bytes.HasPrefix(b, []byte{0x30, 0x26, 0xb2, 0x75}) || // AVI, WMV
		b[0] == 0x47 && b[188] == 0x47 || b[4] == 0x47 && b[196] == 0x47 // TS, M2TS
}

// Name makes text safe as one file or folder name on Linux, macOS and Windows.
func Name(s string) string {
	s = strings.NewReplacer(": ", " - ", ":", "-", "/", "-", "\\", "-", "\"", "'", "?", "", "*", "", "<", "", ">", "", "|", "-").Replace(s)
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	for len(s) > 150 { // leaves room for the year, ID and extension
		r := []rune(s)
		s = string(r[:len(r)-1])
	}
	if s = strings.Trim(s, ". "); s == "" {
		return "Untitled"
	}
	return s
}

// Link points path at target in one step, so a player never finds the file missing.
// It refuses to replace anything that isn't a link.
func Link(target, path string) error {
	if st, err := os.Lstat(path); err == nil && st.Mode()&fs.ModeSymlink == 0 {
		return errors.New("a real file is already there: " + path)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	tmp := path + ".cachearr-new"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Symlink(target, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// Unlink removes a link and nothing else.
func Unlink(path string) error {
	st, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if st.Mode()&fs.ModeSymlink == 0 {
		return errors.New("not a link: " + path)
	}
	return os.Remove(path)
}

// Write replaces a small file in one step.
func Write(path string, b []byte) error {
	tmp := path + ".cachearr-new"
	if err := os.WriteFile(tmp, b, 0o664); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// Size is a file's size, or 0 if it can't be told.
func Size(ctx context.Context, path string) int64 {
	n, _ := try(ctx, 15*time.Second, func() (int64, error) {
		st, err := os.Stat(path)
		if err != nil {
			return 0, err
		}
		return st.Size(), nil
	})
	return n
}
