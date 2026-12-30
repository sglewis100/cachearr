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
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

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
	return proveAt(ctx, path, 60*time.Second, 1, spots)
}

// stretches are places all over a file, one somewhere in each of equal parts.
func stretches(size, length int64) []int64 {
	const parts = 20
	out := []int64{0}
	for n := range int64(parts) {
		from, to := (size-length)*n/parts, (size-length)*(n+1)/parts
		out = append(out, from+rand.Int64N(max(to-from, 1)))
	}
	return append(out, size-length)
}

// ProveWell reads many parts. A file from Usenet is made of thousands of posts, and any of them can be gone
// while the rest still reads fine.
func ProveWell(ctx context.Context, path string) error {
	return proveAt(ctx, path, 3*time.Minute, 4, stretches)
}

func proveAt(ctx context.Context, path string, limit time.Duration, together int, places func(size, length int64) []int64) error {
	ctx, stop := context.WithTimeout(ctx, limit)
	defer stop()
	_, err := try(ctx, limit, func() (struct{}, error) {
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
		const length = 64 << 10
		if st.Size() < length {
			return none, ErrFile
		}
		look := func(at int64) error {
			buf := make([]byte, length)
			if _, err := io.ReadFull(io.NewSectionReader(f, at, length), buf); err != nil {
				return err
			}
			if at == 0 && !video(buf) {
				return ErrFile
			}
			return nil
		}
		list := places(st.Size(), length)
		if err := look(list[0]); err != nil {
			return none, err
		}
		var next atomic.Int64
		errs := make([]error, together)
		var wait sync.WaitGroup
		for n := range together {
			wait.Go(func() {
				for ctx.Err() == nil && errs[n] == nil { // once one place can't be read, or nobody waits any more, the rest don't matter
					at := int(next.Add(1))
					if at >= len(list) {
						return
					}
					if errs[n] = look(list[at]); errs[n] != nil {
						next.Store(int64(len(list)))
					}
				}
			})
		}
		wait.Wait()
		if err := errors.Join(errs...); err != nil {
			return none, err
		}
		if ctx.Err() != nil { // that says nothing about the file
			return none, ErrSlow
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
		bytes.HasPrefix(b, []byte{0, 0, 1, 0xba}) || bytes.HasPrefix(b, []byte{0, 0, 1, 0xb3}) || // MPG, VOB
		b[0] == 0x47 && b[188] == 0x47 || b[4] == 0x47 && b[196] == 0x47 // TS, M2TS
}

// Name makes text safe as one file or folder name on Linux, macOS and Windows.
func Name(s string) string {
	s = strings.NewReplacer(": ", " - ", ":", "-", "/", "-", "\\", "-", "\"", "'", "?", "", "*", "", "<", "", ">", "", "|", "-").Replace(s)
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	s = Cut(s, 150) // leaves room for the year, ID and extension
	if s = strings.Trim(s, ". "); s == "" {
		return "Untitled"
	}
	return s
}

// Cut shortens a text to at most n bytes, between two characters.
func Cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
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
