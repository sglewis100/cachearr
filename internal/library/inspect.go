package library

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/mediaserver"
)

type RiskyLibrary struct {
	Name     string   `json:"name"`
	Settings []string `json:"settings"`
}

// OtherOrder is a library that numbers episodes differently than Cachearr.
type OtherOrder struct {
	Name  string `json:"name"`
	Order string `json:"order"`
}

// ServerSetup is what one media server says about itself. Movies and Shows tell whether one of its
// libraries covers Cachearr's folder; they're also true when Cachearr doesn't use that folder.
type ServerSetup struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Movies    bool           `json:"movies"`
	Shows     bool           `json:"shows"`
	Wide      []string       `json:"wide"`
	Libraries []RiskyLibrary `json:"libraries"`
	Type      string         `json:"type"`
	Order     string         `json:"order"`  // Cachearr's
	Orders    []OtherOrder   `json:"orders"` // libraries with another
	Error     string         `json:"error,omitempty"`
}

// Inspect asks every media server how it's set up. Nothing is changed there. Libraries that don't
// hold Cachearr's titles are left out, since their files are someone else's business.
func (s *Service) Inspect(ctx context.Context) ([]ServerSetup, error) {
	order, err := s.Order(ctx)
	if err != nil {
		return nil, err
	}
	return s.inspectFor(ctx, order)
}

// inspectFor is Inspect for a library with another episode order.
func (s *Service) inspectFor(ctx context.Context, order string) ([]ServerSetup, error) {
	c, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.conn.Ready(ctx, adapter.MediaServer)
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithTimeout(ctx, 25*time.Second)
	defer stop()
	out := make([]ServerSetup, len(list))
	var wg sync.WaitGroup
	for n, r := range list {
		out[n] = ServerSetup{ID: r.ID, Name: r.Name, Wide: []string{}, Libraries: []RiskyLibrary{}, Type: r.Type, Order: order, Orders: []OtherOrder{}}
		x, ok := r.Service.(adapter.Inspector)
		if !ok {
			out[n].Error = "Cachearr can't read the settings of this server."
			continue
		}
		wg.Go(func() { inspect(ctx, x, c, &out[n]) })
	}
	wg.Wait()
	return out, nil
}

func inspect(ctx context.Context, x adapter.Inspector, c Settings, out *ServerSetup) {
	wide, libs, err := x.Inspect(ctx)
	if err != nil {
		out.Error = err.Error()
		return
	}
	out.Wide = append(out.Wide, wide...)
	out.Movies, out.Shows = c.Folder == "", c.Shows == ""
	for _, l := range libs {
		ours, tv := false, false
		for _, f := range l.Folders {
			f = filepath.Clean(f)
			movies, shows := c.Folder != "" && mediaserver.Under(c.Folder, f), c.Shows != "" && mediaserver.Under(c.Shows, f)
			out.Movies, out.Shows, ours = out.Movies || movies, out.Shows || shows, ours || movies || shows
			tv = tv || shows
		}
		if ours && len(l.Risky) > 0 {
			out.Libraries = append(out.Libraries, RiskyLibrary{l.Name, l.Risky})
		}
		if tv && l.Order != "" && out.Order != "" && l.Order != out.Order {
			out.Orders = append(out.Orders, OtherOrder{l.Name, l.Order})
		}
	}
}
