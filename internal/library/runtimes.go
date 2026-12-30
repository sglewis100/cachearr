package library

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"cachearr/internal/naming"
	"cachearr/internal/release"
)

// timeMost is how many files are read without being asked. A pack can have hundreds.
const timeMost = 30

// hush ends the reading of running times. The caller holds the lock.
func (f *handSearch) hush() {
	if f.quiet != nil {
		f.quiet()
		f.quiet = nil
	}
	if o := f.view.Opened; o != nil && o.Times == "reading" {
		n := *o
		n.Times = "ready"
		f.view.Opened = &n
	}
}

// shouldRun tells how many minutes each episode is listed with, or the movie. If at least three files of a
// season all run longer or shorter than that, it's the list that's wrong.
func (s *Service) shouldRun(ctx context.Context, f *handSearch) (map[string]int, map[int]int, error) {
	out, usual := map[string]int{}, map[int]int{}
	if f.kind == naming.Movies {
		m, err := s.get(ctx, f.id)
		if err != nil {
			return nil, nil, err
		}
		out[""] = m.Info.Runtime
		return out, usual, nil
	}
	all, err := s.episodes(ctx, f.id)
	if err != nil {
		return nil, nil, err
	}
	for _, x := range all {
		for _, e := range x.Episodes {
			if e.Runtime > 0 {
				out[fmt.Sprintf("%d/%d", x.Number, e.Number)] = e.Runtime
			}
		}
		if m := usually(x, nil); m > 0 {
			usual[x.Number] = int(m*100 + 0.5)
		}
	}
	return out, usual, nil
}

// TimeFind reads how long the files of the opened release run: those of one season first, and the rest
// when it's asked again. The release is added to the account if it isn't there yet.
func (s *Service) TimeFind(ctx context.Context, kind, id, find string, key, season int) (*Find, error) {
	f, err := s.searchByID(kind, id, find)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	c, dir, o := f.open, f.dir, f.view.Opened
	f.mu.Unlock()
	if c == nil || o == nil || o.Key != key {
		return nil, &Stop{"Choose the release again first."}
	}
	if o.Times == "reading" {
		return f.see(), nil
	}
	if dir != "" {
		s.readTimes(f, season, true)
		return f.see(), nil
	}
	if !s.runFind(ctx, f, "times", "Getting it ready.", func(ctx context.Context) error {
		dir, list, added, err := s.obtainChosen(ctx, f, c)
		if err != nil {
			return err
		}
		f.mu.Lock()
		n := *f.view.Opened
		n.Added = n.Added || added
		n.Where = c.service.Name
		f.dir, f.view.Opened = dir, &n
		// The mount may name its folders differently than the service did.
		f.placed = map[string]string{}
		for _, v := range f.files {
			if m, ok := release.Locate(list, v); ok {
				f.placed[v.Name] = m.Name
			}
		}
		f.mu.Unlock()
		s.readTimes(f, season, false)
		return nil
	}) {
		return nil, &Stop{"Cachearr is still busy with this search."}
	}
	return f.see(), nil
}

// readTimes reads files in the background, so the page can be used meanwhile.
func (s *Service) readTimes(f *handSearch, season int, rest bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o := f.view.Opened
	if o == nil {
		return
	}
	f.hush()
	var list []OpenFile
	for _, v := range o.Files {
		if v.Seconds == 0 && !v.Unread {
			list = append(list, v)
		}
	}
	if !rest && len(list) > timeMost {
		if of := slices.DeleteFunc(slices.Clone(list), func(v OpenFile) bool { return len(v.Episodes) == 0 || v.Season != season }); len(of) > 0 {
			list = of
		}
		list = list[:min(len(list), timeMost)]
	}
	if len(list) == 0 {
		n := *o
		n.Times = "ready"
		f.view.Opened = &n
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	f.quiet = cancel
	n := *o
	n.Times = "reading"
	f.view.Opened = &n
	dir, placed, key, slots := f.dir, f.placed, o.Key, 3
	if f.open.usenet() {
		slots = 2 // these come from the Usenet provider
	}
	// The page has the old lists, so changes go into new ones.
	save := func(change func(*Opened)) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if now := f.view.Opened; !errors.Is(ctx.Err(), context.Canceled) && now != nil && now.Key == key {
			n := *now
			change(&n)
			f.view.Opened = &n
		}
	}
	go func() {
		defer cancel()
		var wg sync.WaitGroup
		turns := make(chan struct{}, slots)
		for _, v := range list {
			turns <- struct{}{}
			wg.Go(func() {
				defer func() { <-turns }()
				if ctx.Err() != nil {
					return
				}
				name, ok := placed[v.Name]
				if !ok {
					name = v.Name
				}
				seconds := 0
				each, stop := context.WithTimeout(ctx, time.Minute)
				defer stop()
				if x, err := s.Probe(each, filepath.Join(dir, name)); err == nil {
					seconds = int(x.Seconds + 0.5)
				}
				set := func(files []OpenFile) []OpenFile {
					files = slices.Clone(files)
					for n := range files {
						if files[n].Name == v.Name {
							files[n].Seconds, files[n].Unread = seconds, seconds == 0
						}
					}
					return files
				}
				save(func(o *Opened) { o.Files, o.Plain = set(o.Files), set(o.Plain) })
			})
		}
		wg.Wait()
		save(func(o *Opened) { o.Times = "ready" })
	}()
}
