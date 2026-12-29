package library

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"cachearr/internal/adapter"
)

var subtitleTypes = []string{".srt", ".ass", ".ssa", ".sub", ".idx", ".vtt", ".smi"}

// dropSubtitles removes the subtitles beside links whose video was replaced by another release or
// removed. A different release is often timed differently, so its subtitles have to be found again.
// Without an app that does that, or if an admin said to leave them, nothing happens.
func (s *Service) dropSubtitles(ctx context.Context, links ...string) {
	links = slices.DeleteFunc(links, func(l string) bool { return l == "" })
	if len(links) == 0 {
		return
	}
	apps, err := s.conn.Ready(ctx, adapter.Subtitles)
	if err != nil {
		s.log.Warn("could not look for subtitles to remove", "error", err)
		return
	}
	for _, a := range apps {
		if f, ok := a.Service.(adapter.SubtitleFinder); !ok || !f.Replaces() {
			return
		}
	}
	if len(apps) == 0 {
		return
	}
	for _, l := range links {
		dir, stem := filepath.Dir(l), strings.TrimSuffix(filepath.Base(l), filepath.Ext(l))
		split := firstPart.MatchString(filepath.Base(l))
		list, _ := os.ReadDir(dir)
		for _, f := range list {
			if f.Type().IsRegular() && (strings.HasPrefix(f.Name(), stem+".") || split && isPart(f.Name(), stem)) && slices.Contains(subtitleTypes, strings.ToLower(filepath.Ext(f.Name()))) {
				if err := os.Remove(filepath.Join(dir, f.Name())); err != nil {
					s.log.Warn("could not remove old subtitles", "path", filepath.Join(dir, f.Name()), "error", err)
				}
			}
		}
	}
}

// isPart reports whether a file belongs to a later part of the episode whose first part has this name.
func isPart(name, first string) bool {
	rest, ok := strings.CutPrefix(name, strings.TrimSuffix(first, "1"))
	return ok && rest != "" && rest[0] >= '2' && rest[0] <= '9'
}
