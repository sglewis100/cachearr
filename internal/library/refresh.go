package library

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/events"
	"cachearr/internal/files"
	"cachearr/internal/release"
)

// News is what a refresh of a title's details brought.
type News struct {
	Changed bool `json:"changed"` // the title's own details, votes aside
	Added   int  `json:"added"`   // episodes
	Updated int  `json:"updated"` // episodes
	gone    bool // TMDB doesn't list the title any more
	folder  string
}

// RefreshMovie gets a movie's details and pictures again, writes them beside its link, and tells the media servers.
func (s *Service) RefreshMovie(ctx context.Context, actor, id string) (*News, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	n, err := s.renewNow(ctx, id, s.renew)
	if err != nil {
		return nil, err
	}
	return n, s.refreshed(ctx, actor, "movie.refreshed", id, m.Info.Title, n)
}

// RefreshShow does the same for a show and its episodes.
func (s *Service) RefreshShow(ctx context.Context, actor, id string) (*News, error) {
	x, err := s.show(ctx, id)
	if err != nil {
		return nil, err
	}
	n, err := s.renewNow(ctx, id, s.renewShow)
	if err != nil {
		return nil, err
	}
	return n, s.refreshed(ctx, actor, "show.refreshed", id, x.Info.Title, n)
}

func (s *Service) renewNow(ctx context.Context, id string, renew func(context.Context, adapter.MetadataSource, string, bool) (*News, error)) (*News, error) {
	meta, err := s.metadata(ctx)
	if err != nil {
		return nil, err
	}
	// A search can hold a title for minutes, which is too long to keep someone waiting.
	s.mu.Lock()
	w := s.busy[id]
	busy := w != nil && !w.idle
	s.mu.Unlock()
	if busy {
		return nil, &Stop{"Cachearr is working on this title. Try again when it's done."}
	}
	// It's finished even if the person leaves the page.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Minute)
	defer cancel()
	n, err := renew(ctx, meta, id, true)
	if err != nil {
		return nil, explain(err)
	}
	if n.gone {
		return nil, &Stop{"TMDB doesn't list this title any more, so its details stay as they are."}
	}
	return n, nil
}

func (s *Service) refreshed(ctx context.Context, actor, action, id, title string, n *News) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	if err := events.AddFor(ctx, s.db, id, actor, action, title, ""); err != nil {
		return err
	}
	if n.folder != "" {
		s.tell(ctx, id, n.folder)
	}
	s.hub.Publish(Topic)
	s.hub.Publish(ShowTopic)
	return nil
}

func encode(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// sameMovie and sameShow leave out votes, which change all the time.
func sameMovie(a, b adapter.Movie) bool {
	a.Score, a.Votes, b.Score, b.Votes = 0, 0, 0, 0
	return bytes.Equal(encode(a), encode(b))
}

func sameShow(a, b adapter.Show) bool {
	a.Score, a.Votes, a.Namesakes, a.Leading = 0, 0, nil, false
	b.Score, b.Votes, b.Namesakes, b.Leading = 0, 0, nil, false
	return bytes.Equal(encode(a), encode(b))
}

// compare counts the episodes that are new, and those with other details than before.
func compare(before []*Season, after []*Episode) (added, updated int) {
	type details struct {
		title, overview, aired string
		at                     int64
		runtime                int
	}
	of := func(e *Episode) details { return details{e.Title, e.Overview, e.Aired, e.AirAt, e.Runtime} }
	old := map[release.Ref]details{}
	for _, x := range before {
		for _, e := range x.Episodes {
			old[e.ref()] = of(e)
		}
	}
	for _, e := range after {
		if was, ok := old[e.ref()]; !ok {
			added++
		} else if was != of(e) {
			updated++
		}
	}
	return
}

// dressEpisodes corrects the details beside linked episodes. Titles are often announced after airing.
func (s *Service) dressEpisodes(ctx context.Context, id string) {
	all, err := s.episodes(ctx, id)
	if err != nil {
		s.log.Warn("could not read a show's episodes", "error", err)
		return
	}
	for _, x := range all {
		sharing := map[string][]*Episode{} // one file can hold several episodes
		for _, e := range x.Episodes {
			if e.link != "" {
				sharing[e.link] = append(sharing[e.link], e)
			}
		}
		for link, es := range sharing {
			if _, err := os.Lstat(link); err != nil {
				continue
			}
			want := episodeNFO(es)
			if have, err := os.ReadFile(details(link)); err == nil && bytes.Equal(have, want) {
				continue
			}
			if err := files.Write(details(link), want); err != nil {
				s.log.Warn("could not write episode details", "error", err)
			}
		}
	}
}
