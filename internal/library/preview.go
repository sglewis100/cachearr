package library

import (
	"context"
	"errors"
	"os"

	"cachearr/internal/preview"
)

// Preview is what a file says about itself, next to what it should be.
type Preview struct {
	*preview.Info
	Title    string           `json:"title"`   // the release
	Minutes  int              `json:"minutes"` // how long it should run, or 0
	Length   int              `json:"length"`  // seconds in a clip
	Hardware preview.Hardware `json:"hardware"`
}

func (s *Service) fileOf(ctx context.Context, id string, season, number int) (*linked, error) {
	list, err := s.linkedFiles(ctx)
	if err != nil {
		return nil, err
	}
	f := s.pick(list, id, season, number)
	if f == nil {
		return nil, &Stop{"There's no file to preview yet."}
	}
	return f, nil
}

func unplayable(ctx context.Context, err error) error {
	switch {
	case err == nil || ctx.Err() != nil:
		return err
	case errors.Is(err, preview.ErrMissing):
		return &Stop{"Previews need FFmpeg, which isn't installed with this copy of Cachearr."}
	case errors.Is(err, preview.ErrMemory):
		return &Stop{"There wasn't enough memory to make this preview. The file itself may be fine. If Cachearr's container has a memory limit, raise it."}
	case errors.Is(err, preview.ErrSlow):
		return &Stop{"The file took too long to read. Try again in a minute. If it keeps happening, use Fix."}
	}
	return &Stop{"No preview could be made from this file. If it doesn't play in your media server either, use Fix."}
}

// Preview reads the description of a movie's file, or an episode's.
func (s *Service) Preview(ctx context.Context, id string, season, number int) (*Preview, error) {
	f, err := s.fileOf(ctx, id, season, number)
	if err != nil {
		return nil, err
	}
	p := &Preview{Title: f.title, Length: preview.Length}
	if f.show {
		seasons, err := s.episodes(ctx, id)
		if err != nil {
			return nil, err
		}
		for _, x := range seasons {
			for _, e := range x.Episodes {
				for _, r := range f.refs {
					if e.Season == r.Season && e.Number == r.Number {
						p.Minutes += e.Runtime
					}
				}
			}
		}
	} else {
		m, err := s.get(ctx, id)
		if err != nil {
			return nil, err
		}
		p.Minutes = m.Info.Runtime
	}
	if p.Info, err = s.Clips.Look(ctx, f.link); err != nil {
		s.log.Warn("preview failed", "release", f.title, "error", err)
		return nil, unplayable(ctx, err)
	}
	p.Hardware = s.Clips.Hardware(ctx)
	return p, nil
}

// MakeClip converts a few seconds of a file for the browser.
func (s *Service) MakeClip(ctx context.Context, id string, season, number int, at float64, audio int, long bool) (*preview.Clip, error) {
	length := preview.Length
	if long {
		length = preview.Long
	}
	f, err := s.fileOf(ctx, id, season, number)
	if err != nil {
		return nil, err
	}
	x, err := s.Clips.Look(ctx, f.link)
	var c *preview.Clip
	if err == nil {
		c, err = s.Clips.Make(ctx, f.link, x, at, audio, length)
	}
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("preview failed", "release", f.title, "error", err)
		}
		return nil, unplayable(ctx, err)
	}
	return c, nil
}

func (s *Service) OpenClip(id string) (*os.File, error) {
	f, err := s.Clips.Open(id)
	if errors.Is(err, preview.ErrGone) {
		return nil, ErrNotFound
	}
	return f, err
}
