package library

import (
	"cmp"
	"context"
	"crypto/rand"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"cachearr/internal/adapter"
	"cachearr/internal/files"
	"cachearr/internal/naming"
	"cachearr/internal/release"
)

// LibraryCheck compares every title's folder with what's on record. It only looks at names, so it's
// quick, and it changes nothing.
type LibraryCheck struct {
	Checked int            `json:"checked"` // titles with a folder
	Titles  []*FolderTitle `json:"titles"`  // only those that differ
	Strays  []*Stray       `json:"strays"`
	Trouble []string       `json:"trouble"`
}

type FolderTitle struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Title string `json:"title"`
	Year  int    `json:"year"`
	Found int    `json:"found"` // videos Cachearr doesn't know
	Gone  int    `json:"gone"`  // files on record that aren't there

	folder string
	links  map[string]bool // whether it's the first file of what it holds
}

// Stray is something in a library folder that belongs to no title.
type Stray struct {
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Files int    `json:"files"`
}

func (s *Service) CheckLibrary(ctx context.Context) (*LibraryCheck, error) {
	set, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	out := &LibraryCheck{Titles: []*FolderTitle{}, Strays: []*Stray{}, Trouble: []string{}}
	by, all := map[string]*FolderTitle{}, []*FolderTitle{}
	rows, err := s.db.QueryContext(ctx, `SELECT 'movies',m.id,m.title,m.year,m.folder,m.link,'' FROM movies m WHERE m.folder<>''
		UNION ALL SELECT DISTINCT 'shows',s.id,s.title,s.year,s.folder,COALESCE(e.link,''),COALESCE(c.parts,'') FROM shows s LEFT JOIN episodes e ON e.show_id=s.id AND e.link<>''
		LEFT JOIN episode_copies c ON c.show_id=e.show_id AND c.season=e.season AND c.number=e.number AND c.current=1 WHERE s.folder<>''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t FolderTitle
		var link, parts string
		if err := rows.Scan(&t.Kind, &t.ID, &t.Title, &t.Year, &t.folder, &link, &parts); err != nil {
			return nil, err
		}
		x := by[t.ID]
		if x == nil {
			x = &t
			x.links = map[string]bool{}
			by[t.ID], all = x, append(all, x)
		}
		if link == "" {
			continue
		}
		x.links[link] = true
		pieces := unpacked(parts)
		if !allThere(link, pieces) {
			x.Gone++
		}
		for n := 1; n < len(pieces); n++ {
			x.links[partLink(link, n+1, pieces[n].Target)] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// A library that isn't mounted would look as if everything was deleted.
	known, away := map[string]bool{}, map[string]bool{}
	for _, t := range all {
		known[t.folder] = true
		if root := filepath.Dir(t.folder); !away[root] && reachable(t.folder) != nil {
			away[root] = true
		}
	}
	type root struct{ kind, path string }
	for _, r := range []root{{naming.Movies, set.Folder}, {naming.Shows, set.Shows}} {
		if r.path == "" || away[r.path] {
			continue
		}
		list, err := os.ReadDir(r.path)
		if err != nil {
			away[r.path] = true
			continue
		}
		loose := 0
		for _, d := range list {
			p := filepath.Join(r.path, d.Name())
			if known[p] || strings.HasPrefix(d.Name(), ".") {
				continue
			}
			if !d.IsDir() {
				if release.IsVideo(p) {
					loose++
				}
				continue
			}
			if slices.ContainsFunc(all, func(t *FolderTitle) bool { return within(t.folder, p) }) || p == set.Folder || p == set.Shows {
				continue // titles are deeper in it
			}
			if found, _ := videosIn(p); len(found) > 0 {
				out.Strays = append(out.Strays, &Stray{r.kind, d.Name(), len(found)})
			}
		}
		if loose > 0 {
			out.Strays = append(out.Strays, &Stray{r.kind, "", loose})
		}
	}
	for path := range away {
		out.Trouble = append(out.Trouble, "The folder "+path+" can't be reached or is empty. Check that your library is mounted.")
	}
	slices.Sort(out.Trouble)
	var wait sync.WaitGroup
	turns := make(chan struct{}, 4)
	for _, t := range all {
		if away[filepath.Dir(t.folder)] {
			continue
		}
		out.Checked++
		wait.Go(func() {
			turns <- struct{}{}
			defer func() { <-turns }()
			if ctx.Err() != nil {
				return
			}
			list, _ := videosIn(t.folder)
			for _, p := range list {
				if !t.links[p] {
					t.Found++
				}
			}
		})
	}
	wait.Wait()
	for _, t := range all {
		if !away[filepath.Dir(t.folder)] && t.Found+t.Gone > 0 {
			out.Titles = append(out.Titles, t)
		}
	}
	slices.SortFunc(out.Titles, func(a, b *FolderTitle) int { return cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)) })
	return out, ctx.Err()
}

// InMount is a release's folder in a mount.
type InMount struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Mount string `json:"mount"`
}

type InMounts struct {
	Total   int       `json:"total"`
	List    []InMount `json:"list"`
	Trouble []string  `json:"trouble"`
}

const mountMost = 50

// FindInMounts looks for release folders by the words in their names.
func (s *Service) FindInMounts(ctx context.Context, q string) (*InMounts, error) {
	out := &InMounts{List: []InMount{}, Trouble: []string{}}
	words := strings.Fields(plainName(q))
	if len(words) == 0 {
		return out, nil
	}
	mounts, err := s.conn.Ready(ctx, adapter.Mount)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, m := range mounts {
		x, ok := m.Service.(adapter.Mounter)
		if !ok || seen[x.Root()] {
			continue
		}
		seen[x.Root()] = true
		type answer struct {
			list []fs.DirEntry
			err  error
		}
		got := make(chan answer, 1) // a mount that hangs shouldn't hold up the page
		go func() {
			list, err := os.ReadDir(x.Root())
			got <- answer{list, err}
		}()
		var a answer
		select {
		case a = <-got:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if a.err != nil {
			out.Trouble = append(out.Trouble, m.Name+" can't be read right now.")
			continue
		}
		for _, d := range a.list {
			name := plainName(d.Name())
			if d.IsDir() && !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(name, w) }) {
				out.List = append(out.List, InMount{filepath.Join(x.Root(), d.Name()), d.Name(), m.Name})
			}
		}
	}
	slices.SortFunc(out.List, func(a, b InMount) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Mount, b.Mount))
	})
	out.Total = len(out.List)
	out.List = out.List[:min(mountMost, out.Total)]
	return out, nil
}

func plainName(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\'' || r == '’':
			return -1
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			return unicode.ToLower(r)
		}
		return ' '
	}, s)
}

var errMount = &Stop{"That folder isn't in one of your mounts any more. Look for it again."}

// mounted checks a folder that came from a page. It has to be inside a mount.
func (s *Service) mounted(ctx context.Context, folder string) error {
	mounts, err := s.conn.Ready(ctx, adapter.Mount)
	if err != nil {
		return err
	}
	if filepath.IsAbs(folder) && filepath.Clean(folder) == folder {
		for _, m := range mounts {
			if x, ok := m.Service.(adapter.Mounter); ok && within(folder, x.Root()) {
				if _, err := os.Stat(folder); err == nil {
					return nil
				}
			}
		}
	}
	return errMount
}

// home names the folder of a title that has none yet, without making it.
func (s *Service) home(ctx context.Context, t *titled) error {
	if t.folder != "" {
		return nil
	}
	set, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	root, called := set.Folder, "movies"
	if t.kind == naming.Shows {
		root, called = set.Shows, "shows"
	}
	if _, err := os.Stat(root); root == "" || err != nil {
		return &Stop{"The " + called + " folder can't be reached. Check it in Settings."}
	}
	p, err := s.naming(ctx, t.kind)
	if err != nil {
		return err
	}
	t.folder, err = s.newFolder(ctx, root, p, t.facts, t.id)
	return err
}

// bring links files from a folder in a mount into the title's folder, so that they can be added like
// any other. It returns them with their new paths, and where they wait until they get their names.
func (s *Service) bring(ctx context.Context, t *titled, from string, list []AddFile) (_ []AddFile, waiting string, _ error) {
	if err := s.mounted(ctx, from); err != nil {
		return nil, "", err
	}
	fresh := t.folder == ""
	if err := s.home(ctx, t); err != nil {
		return nil, "", err
	}
	waiting = filepath.Join(t.folder, ".adding-"+rand.Text())
	if err := os.MkdirAll(waiting, 0o775); err != nil {
		return nil, "", &Stop{"The folder couldn't be created: " + reason(err)}
	}
	if fresh {
		if _, err := s.db.ExecContext(ctx, "UPDATE "+t.kind+" SET folder=? WHERE id=? AND folder=''", t.folder, t.id); err != nil {
			return nil, waiting, err
		}
	}
	out, n := make([]AddFile, len(list)), 0
	link := func(p string) (string, error) {
		target, ok := inFolder(from, p)
		if !ok {
			return p, nil // it's reported as not there
		}
		n++
		path := filepath.Join(waiting, strconv.Itoa(n), filepath.Base(p))
		if err := cmp.Or(os.MkdirAll(filepath.Dir(path), 0o775), files.Link(target, path)); err != nil {
			return "", &Stop{"The link couldn't be made: " + reason(err)}
		}
		return under(t.folder, path), nil
	}
	for i, a := range list {
		a.Rename = true
		var err error
		if a.Path, err = link(a.Path); err != nil {
			return nil, waiting, err
		}
		more := make([]string, len(a.More))
		for k, p := range a.More {
			if more[k], err = link(p); err != nil {
				return nil, waiting, err
			}
		}
		a.More, out[i] = more, a
	}
	return out, waiting, nil
}
