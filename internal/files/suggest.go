package files

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	mostRead     = 5000 // a debrid mount can hold far more than anyone would choose from
	mostSuggests = 50
)

// At most this many looks run at once. One at a mount that hangs may never come back.
var looking = make(chan struct{}, 4)

// The container's own folders, where nobody keeps a library.
var system = []string{"bin", "boot", "dev", "etc", "lib", "lib32", "lib64", "libx32", "proc", "root", "run", "sbin", "sys", "usr", "var"}

// Suggest lists folders that a path someone is typing could become: those beside it that start the
// same way, and those inside it once it's a folder. It says nothing rather than fail.
func Suggest(ctx context.Context, path string) []string {
	if path == "" {
		path = "/"
	}
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return []string{}
	}
	select {
	case looking <- struct{}{}:
	default:
		return []string{}
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	found := make(chan []string, 1)
	go func() {
		defer func() { <-looking }()
		parent, start := filepath.Split(path)
		list := folders(filepath.Clean(parent), start)
		if start != "" && slices.Contains(list, filepath.Clean(path)) {
			list = append(list, folders(filepath.Clean(path), "")...)
		}
		found <- list[:min(len(list), mostSuggests)]
	}()
	select {
	case list := <-found:
		return list
	case <-ctx.Done():
		return []string{}
	}
}

func folders(parent, start string) []string {
	out := []string{}
	d, err := os.Open(parent)
	if err != nil {
		return out
	}
	defer d.Close()
	list, _ := d.ReadDir(mostRead)
	for _, e := range list {
		name := e.Name()
		if len(name) < len(start) || !strings.EqualFold(name[:len(start)], start) || strings.HasPrefix(name, ".") && !strings.HasPrefix(start, ".") {
			continue
		}
		if parent == "/" && slices.Contains(system, name) {
			continue
		}
		full := filepath.Join(parent, name)
		if e.Type()&fs.ModeSymlink != 0 {
			if i, err := os.Stat(full); err != nil || !i.IsDir() {
				continue
			}
		} else if !e.IsDir() {
			continue
		}
		out = append(out, full)
	}
	slices.Sort(out)
	return out
}
