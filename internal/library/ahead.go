package library

import (
	"context"
	"slices"
	"strings"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/release"
)

// While a release is being added and read, which can take a minute, the indexers have nothing to do.
// So the next search starts meanwhile, one ahead at most. It's only done where it would be needed
// anyway, so indexers get no more searches than before.

// ahead is a search whose turn hasn't come yet.
type ahead struct {
	key    string
	at     time.Time
	done   chan struct{}
	list   []*candidate
	err    error
	cancel context.CancelFunc
}

// earlyKeep is how long the next season's results stay useful.
const earlyKeep = 10 * time.Minute

func aheadKey(names, words []string) string {
	return strings.Join(names, "\x00") + "\x01" + strings.Join(words, "\x00")
}

func (h *hunt) begin(ctx context.Context, names, words []string) *ahead {
	ctx, cancel := context.WithCancel(ctx)
	a := &ahead{key: aheadKey(names, words), at: time.Now(), done: make(chan struct{}), cancel: cancel}
	go func() {
		defer close(a.done)
		defer cancel()
		a.list, a.err = h.ask(ctx, h.t, names, words)
	}()
	return a
}

// ask searches the indexers for the words, under each name.
func (h *hunt) ask(ctx context.Context, t *tools, names, words []string) ([]*candidate, error) {
	var fresh []*candidate
	for _, w := range words {
		for _, name := range names {
			list, err := h.gather(ctx, t, func(x adapter.IndexerService) ([]adapter.Release, error) {
				return x.SearchTV(ctx, strings.TrimSpace(name+" "+w), t.usenet())
			}, h.judge)
			if err != nil {
				return nil, err
			}
			for _, c := range list {
				if !slices.ContainsFunc(fresh, c.same) {
					fresh = append(fresh, c)
				}
			}
		}
	}
	return fresh, nil
}

func (h *hunt) judge(r adapter.Release) *candidate {
	v, refs := h.series.Judge(r, h.profile, []string{"en"})
	return &candidate{r: r, v: v, refs: refs}
}

// offers returns what the indexers have, from the search that was started ahead if it's this one.
func (h *hunt) offers(ctx context.Context, names, words []string) ([]*candidate, error) {
	key := aheadKey(names, words)
	if a := h.next; a != nil {
		h.next = nil
		if a.key == key {
			select {
			case <-a.done:
				if a.err == nil {
					return a.list, nil
				}
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		} else {
			a.cancel()
			<-a.done
		}
	}
	h.mu.Lock()
	a := h.early[h.x.ID]
	if a != nil && a.key == key {
		delete(h.early, h.x.ID)
	}
	h.mu.Unlock()
	if a != nil && a.key == key && time.Since(a.at) < earlyKeep {
		select {
		case <-a.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if a.err == nil {
			for n, c := range a.list { // the show or its profile may have changed
				x := h.judge(c.r)
				if x.v.Rejected == "" && c.r.Hash == "" && !c.r.Usenet {
					x.v.Rejected = c.v.Rejected
				}
				x.from = c.from
				a.list[n] = x
			}
			return a.list, nil
		}
	}
	return h.ask(ctx, h.t, names, words)
}

// covered reports whether something found so far may hold an episode.
func (h *hunt) covered(ok func(release.Ref) bool) bool {
	return slices.ContainsFunc(h.list, func(c *candidate) bool {
		return !c.tried && c.ready() && c.v.Rejected == "" && slices.ContainsFunc(c.refs, ok)
	})
}

// lookAhead starts the next search, if something is about to be added that doesn't make it needless.
func (h *hunt) lookAhead(ctx context.Context) {
	if h.next != nil || h.q.Hash != "" || h.q.Upgrade || !h.covered(func(r release.Ref) bool { return h.left[r] != nil }) {
		return
	}
	if len(h.after) > 0 && time.Since(h.started) < searchTime {
		for _, e := range h.after {
			if h.left[e.ref()] == nil {
				continue
			}
			if !h.covered(func(r release.Ref) bool { return r == e.ref() }) {
				h.next = h.begin(ctx, h.x.names(), episodeWords(h.x, h.series, e))
			}
			return
		}
	}
	// The next season's search is needed only once this season is done, by another job.
	n := h.following
	if n == nil || h.after != nil || h.covered(func(r release.Ref) bool { return r.Season != h.season.Number }) {
		return
	}
	h.following = nil
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	ctx = context.WithValue(ctx, tallyKey{}, nil) // it isn't part of this search
	a := h.begin(ctx, h.x.names(), h.packWords(n.Number, n.Episodes))
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, old := range h.early {
		if id == h.x.ID || time.Since(old.at) > earlyKeep {
			old.cancel()
			delete(h.early, id)
		}
	}
	h.early[h.x.ID] = a
	go func() { <-a.done; cancel() }()
}

// stopAhead ends a search nobody will use any more.
func (h *hunt) stopAhead() {
	if h.next != nil {
		h.next.cancel()
		<-h.next.done
		h.next = nil
	}
}
