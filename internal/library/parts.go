package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"cachearr/internal/adapter"
	"cachearr/internal/files"
	"cachearr/internal/release"
)

// An episode that comes in several files has a link for each, named the same but for their ends: pt1, pt2
// and so on. The first one is the episode's link on record, and the others follow from it.

type piece struct {
	Target string `json:"target"`
	Size   int64  `json:"size"`
}

// held is a file about to be linked, or several that are one episode.
type held struct {
	size  int64
	parts []piece // all of them, or none if there's one file
	sure  bool    // the whole release showed what it is
	named string  // the order its name follows, if that isn't the show's
	doubt string  // why someone should check it
}

func packed(parts []piece) string {
	if len(parts) < 2 {
		return ""
	}
	b, _ := json.Marshal(parts)
	return string(b)
}

func unpacked(s string) (out []piece) {
	if s != "" {
		json.Unmarshal([]byte(s), &out)
	}
	return out
}

func piecesOf(dir string, list []adapter.File) (out []piece) {
	for _, f := range list {
		out = append(out, piece{filepath.Join(dir, f.Name), f.Size})
	}
	return out
}

// holding describes the files that a release has for an episode.
func holding(dir string, x *release.Sorted, r release.Ref) held {
	return held{size: x.Size(r), parts: piecesOf(dir, x.Parts[r]), sure: x.Told(r), doubt: x.Part[r]}
}

var firstPart = regexp.MustCompile(`^(.* - pt)1(\.[^.]+)$`)

// partLink is where part n of an episode goes, from the link of the first.
func partLink(link string, n int, target string) string {
	m := firstPart.FindStringSubmatch(link)
	if m == nil || n < 2 {
		return link
	}
	return m[1] + strconv.Itoa(n) + strings.ToLower(filepath.Ext(target))
}

// otherParts lists the links on disk that go with a first part, by their number.
func otherParts(link string) map[int]string {
	m := firstPart.FindStringSubmatch(link)
	if m == nil {
		return nil
	}
	out := map[int]string{}
	list, _ := os.ReadDir(filepath.Dir(link))
	base := filepath.Base(m[1])
	for _, f := range list {
		rest, ok := strings.CutPrefix(f.Name(), base)
		if !ok || f.Type()&fs.ModeSymlink == 0 || !release.IsVideo(f.Name()) {
			continue
		}
		if n, err := strconv.Atoi(strings.TrimSuffix(rest, filepath.Ext(rest))); err == nil && n > 1 {
			out[n] = filepath.Join(filepath.Dir(link), f.Name())
		}
	}
	return out
}

// linkAll links an episode. The later parts come first, so the first is never there without them.
func linkAll(target, link string, parts []piece) error {
	want := map[string]bool{}
	for n := 1; n < len(parts); n++ {
		to := partLink(link, n+1, parts[n].Target)
		if to == link {
			return errors.New("no name for part " + strconv.Itoa(n+1))
		}
		if err := files.Link(parts[n].Target, to); err != nil {
			return err
		}
		want[to] = true
	}
	if err := files.Link(target, link); err != nil {
		return err
	}
	for _, p := range otherParts(link) {
		if !want[p] {
			files.Unlink(p)
		}
	}
	return nil
}

// unlinkAll removes an episode's links and nothing else.
func unlinkAll(link string) error {
	others := otherParts(link)
	if err := files.Unlink(link); err != nil {
		return err
	}
	for _, p := range others {
		if err := files.Unlink(p); err != nil {
			return err
		}
	}
	return nil
}

// allThere reports whether every link of an episode is in its folder.
func allThere(link string, parts []piece) bool {
	for n := 1; n < len(parts); n++ {
		if !there(partLink(link, n+1, parts[n].Target)) {
			return false
		}
	}
	return there(link)
}

// proveAll reads a few places in a file, and in the other parts if there are any.
func proveAll(ctx context.Context, target string, parts []piece) error {
	if err := files.Prove(ctx, target); err != nil {
		return err
	}
	for _, p := range parts[min(1, len(parts)):] {
		if err := files.Prove(ctx, p.Target); err != nil {
			return err
		}
	}
	return nil
}

// proveParts is proveAll with an error that says what to do about it. A file from Usenet is read in many places.
func proveParts(ctx context.Context, target string, parts []piece, usenet bool) error {
	if err := prove(ctx, target, usenet); err != nil {
		return err
	}
	for _, p := range parts[min(1, len(parts)):] {
		if err := prove(ctx, p.Target, usenet); err != nil {
			return err
		}
	}
	return nil
}

func partsNote(n int) string {
	if n < 2 {
		return ""
	}
	return fmt.Sprintf(", in %d files", n)
}
