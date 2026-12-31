package library

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/files"
	"cachearr/internal/integrations"
	"cachearr/internal/release"
	"cachearr/internal/remote"
)

// To find out whether a Usenet release is cached, its NZB file has to be downloaded from the indexer
// first. Indexers limit that, so only a few of the best are, and only if no cached torrent is as good.
const (
	nzbAsks = 25                  // releases to ask TorBox about in one search
	nzbKeep = 30 * 24 * time.Hour // how long they're remembered
)

// nzbTries is how many files to download in one search, only to look them up in the cache.
var nzbTries = 5

// usenetOn returns the mount that adds Usenet releases to a debrid service, or nil.
func (t *tools) usenetOn(service string) adapter.UsenetMount {
	for _, m := range t.mounts {
		if x, ok := m.(adapter.UsenetMount); ok && x.ServesUsenet(service) {
			return x
		}
	}
	return nil
}

// usenetFor is the same, if Usenet is turned on for the service. What was added before keeps working without.
func (t *tools) usenetFor(d *integrations.Ready) adapter.UsenetMount {
	if ownUsenet(d) {
		return nil
	}
	if x, ok := d.Service.(adapter.UsenetChecker); !ok || !x.UsesUsenet() {
		return nil
	}
	return t.usenetOn(d.Type)
}

func ownUsenet(d *integrations.Ready) bool { return d.Type == adapter.OwnUsenet }

// addOwn takes note of the person's own Usenet provider, which has its own mount.
func (t *tools) addOwn(all []integrations.Ready) {
	for n := range all {
		if p, ok := all[n].Service.(adapter.UsenetProvider); ok && t.own == nil && p.ServesUsenet(all[n].Type) {
			t.own = &all[n]
			t.mounts = append(t.mounts, p)
		}
	}
}

// offerOwn gives the Usenet releases that no debrid service has cached to the person's own provider.
// Their files are downloaded only when it's their turn.
func (s *Service) offerOwn(ctx context.Context, t *tools, list []*candidate, cached func(*candidate) bool) error {
	if t.own == nil {
		return nil
	}
	avoid, err := s.avoided(ctx, t, t.own.Type)
	if err != nil {
		return err
	}
	equal := t.own.Service.(adapter.UsenetProvider).Equal()
	for _, c := range list {
		if !c.r.Usenet && !release.IsNZB(c.r.Hash) || cached(c) {
			continue
		}
		if c.capped { // by a limit that's for another service
			c.v.Rejected, c.capped = "", false
		}
		if c.v.Rejected != "" {
			continue
		}
		if err := s.known(ctx, c); err != nil {
			return err
		}
		if c.v.Rejected != "" {
			continue
		}
		if no, bad := avoid[c.r.Hash]; bad && c.r.Hash != "" {
			c.v.Rejected = no.why
			continue
		}
		c.service, c.last, c.unasked = t.own, !equal, false
		p := release.Point{Label: availability, Value: "From your own Usenet provider", Got: 0, Max: cachedGain}
		if equal {
			p.Got = cachedGain
		}
		c.available(p)
	}
	return nil
}

// fetchOwn downloads the file of a release whose turn has come. A season can come as one release for
// each episode, so only the day's limit counts here, and that a search ends after a few failures.
func (s *Service) fetchOwn(ctx context.Context, t *tools, mount adapter.UsenetMount, c *candidate) error {
	if err := s.grab(ctx, t, mount.Daily(), c); err != nil {
		return err
	}
	if c.r.Hash == "" {
		if c.v.Rejected != "" {
			c.nofile = c.v.Rejected
		}
		t.nofile = c.nofile
		return &adapter.Refused{Message: c.nofile, Limit: true}
	}
	avoid, err := s.avoided(ctx, t, c.service.Type)
	if err != nil {
		return err
	}
	if no, bad := avoid[c.r.Hash]; bad && !t.chosen { // another indexer has the same one
		c.nofile = no.why
		return &adapter.Refused{Message: no.why, Limit: true}
	}
	return nil
}

// usenet reports whether Usenet releases are of any use.
func (t *tools) usenet() bool {
	return t.own != nil || slices.ContainsFunc(t.debrids, func(d integrations.Ready) bool { return t.usenetFor(&d) != nil })
}

// reach returns the mount for one release on a service.
func (t *tools) reach(service, hash string) adapter.Mounter {
	if !release.IsNZB(hash) {
		return t.mountFor(service)
	}
	if m := t.usenetOn(service); m != nil {
		return m
	}
	return nil
}

// checkUsenet looks for Usenet releases in the cache, after the torrents have been.
func (s *Service) checkUsenet(ctx context.Context, t *tools, list []*candidate, mark func(*candidate, *integrations.Ready, *adapter.Cached, map[string]avoided)) error {
	var news []*candidate
	enough, asks := -1000, 0
	seen := map[string]bool{}
	for _, c := range list {
		if c.r.Usenet && c.v.Rejected == "" {
			news = append(news, c)
		} else if !c.r.Usenet && c.service != nil && c.v.Rejected == "" {
			enough = max(enough, c.v.Score()+cachedGain)
		}
	}
	slices.SortStableFunc(news, func(a, b *candidate) int { return b.v.Score() - a.v.Score() })
	for n := range t.debrids {
		d := &t.debrids[n]
		mount := t.usenetFor(d)
		check, ok := d.Service.(adapter.UsenetChecker)
		if mount == nil || !ok {
			continue
		}
		avoid, err := s.avoided(ctx, t, d.Type)
		if err != nil {
			return err
		}
		room, err := s.allowance(ctx, d)
		if err != nil {
			return err
		}
		for _, c := range news {
			if err := s.known(ctx, c); err != nil {
				return err
			}
			if no := room.over(c.r.Size); no != "" && !room.held[c.r.Hash] { // no use in downloading its file
				c.v.Rejected, c.capped = no, true
				continue
			}
			c.unasked = true
			picked := t.pick != "" && c.r.Hash == t.pick
			if !picked && (t.pick != "" || c.v.Score()+cachedGain <= enough || asks >= nzbAsks) {
				continue
			}
			if c.r.Hash == "" && t.grabbed < nzbTries {
				if err := s.grab(ctx, t, mount.Daily(), c); err != nil {
					return err
				}
			}
			if c.r.Hash == "" {
				continue
			}
			if seen[c.r.Hash] {
				c.v.Rejected, c.unasked = "Another indexer offers the same release.", false
				continue
			}
			seen[c.r.Hash] = true
			asks++
			keys, _, err := s.nzbKeys(ctx, c.r.Hash)
			if err != nil {
				return err
			}
			have, err := check.CachedUsenet(ctx, keys)
			if err != nil { // torrents can still be used
				t.failure = err
				return nil
			}
			c.unasked = false
			if have != nil {
				mark(c, d, have, avoid)
			}
		}
	}
	return nil
}

// known fills in the hash of a release whose file was downloaded before.
func (s *Service) known(ctx context.Context, c *candidate) error {
	if c.r.Hash != "" || c.r.Source == "" {
		return nil
	}
	err := s.db.QueryRowContext(ctx, "SELECT hash FROM nzb_offers WHERE source=? AND at>?", c.r.Source, s.Now().Add(-nzbKeep).Unix()).Scan(&c.r.Hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err == nil && c.r.Hash == "" {
		c.v.Rejected = "The indexer's file for it is no good."
	}
	return err
}

func (s *Service) nzbKeys(ctx context.Context, hash string) (keys []string, remote string, err error) {
	var b string
	if err = s.db.QueryRowContext(ctx, "SELECT keys,remote FROM nzbs WHERE hash=?", hash).Scan(&b, &remote); errors.Is(err, sql.ErrNoRows) {
		return []string{release.BareNZB(hash)}, "", nil
	} else if err == nil {
		err = json.Unmarshal([]byte(b), &keys)
	}
	return
}

// grab downloads the file of one release, if there's still room for that. Otherwise the candidate says why not.
func (s *Service) grab(ctx context.Context, t *tools, daily int, c *candidate) error {
	if c.v.Rejected != "" {
		return nil
	}
	if c.nofile = "Its NZB file can't be downloaded any more."; c.from == nil {
		return nil
	}
	now := s.Now()
	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM nzb_offers WHERE at>?", now.Add(-24*time.Hour).Unix()).Scan(&n); err != nil {
		return err
	}
	if n >= daily {
		c.nofile = fmt.Sprintf("The limit of %d NZB files a day is reached.", daily)
		return nil
	}
	t.grabbed++
	b, err := c.from.NZB(ctx, &c.r)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil { // the indexer's limit, perhaps, so it's asked again another time
		c.nofile = cmp.Or(c.r.Indexer, "The indexer") + " didn't provide the NZB file. It may be down, or your limit there may be reached."
		return nil
	}
	c.nofile = ""
	hash, keys, err := release.NZBKeys(b)
	if err != nil {
		c.v.Rejected = "The indexer's file for it is no good."
	} else if err := s.keepNZB(hash, b); err != nil {
		return err
	}
	if hash != "" {
		k, _ := json.Marshal(keys)
		if _, err := s.db.ExecContext(ctx, "INSERT INTO nzbs(hash,keys,at) VALUES(?,?,?) ON CONFLICT DO UPDATE SET keys=excluded.keys, at=excluded.at", hash, string(k), now.Unix()); err != nil {
			return err
		}
	}
	c.r.Hash = hash
	_, err = s.db.ExecContext(ctx, "INSERT INTO nzb_offers(source,hash,at) VALUES(?,?,?) ON CONFLICT DO UPDATE SET hash=excluded.hash, at=excluded.at", c.r.Source, hash, now.Unix())
	return err
}

func (s *Service) nzbFile(hash string) string {
	return filepath.Join(filepath.Dir(s.art), "nzb", release.BareNZB(hash)+".gz")
}

func (s *Service) keepNZB(hash string, b []byte) error {
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	z.Write(b)
	z.Close()
	path := s.nzbFile(hash)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return files.Write(path, buf.Bytes())
}

func (s *Service) readNZB(hash string) ([]byte, error) {
	f, err := os.Open(s.nzbFile(hash))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(z)
}

// tidyNZBs forgets old files. What's in use is still known by its hash.
func (s *Service) tidyNZBs(ctx context.Context) error {
	old := s.Now().Add(-nzbKeep)
	if _, err := s.db.ExecContext(ctx, "DELETE FROM nzb_offers WHERE at<=?", old.Unix()); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM nzbs WHERE at<=? AND hash NOT IN (SELECT hash FROM copies UNION SELECT hash FROM episode_copies UNION SELECT hash FROM backups UNION SELECT hash FROM sport_files)`, old.Unix()); err != nil {
		return err
	}
	dir := filepath.Dir(s.nzbFile("x"))
	list, _ := os.ReadDir(dir)
	for _, e := range list {
		if i, err := e.Info(); err == nil && filepath.Ext(e.Name()) == ".gz" && i.ModTime().Before(old) {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	return nil
}

// theirs is what a debrid service calls a release: its own hash for a Usenet one.
func (s *Service) theirs(ctx context.Context, hash string) (string, error) {
	if !release.IsNZB(hash) {
		return hash, nil
	}
	_, remote, err := s.nzbKeys(ctx, hash)
	if err == nil && remote != "" {
		return release.NZBHash(remote), nil
	}
	return hash, err
}

// addUsenet adds a cached Usenet release, unless the account still has it from before.
func (s *Service) addUsenet(ctx context.Context, m adapter.UsenetMount, c *candidate) (added bool, _ error) {
	if h, ok := c.service.Service.(adapter.Holder); ok {
		theirs, err := s.theirs(ctx, c.r.Hash)
		if err != nil {
			return false, err
		}
		if has, err := h.Holds(ctx, theirs); err != nil || has {
			return false, err
		}
	}
	if err := s.allowed(ctx, c); err != nil {
		return false, err
	}
	b, err := s.readNZB(c.r.Hash)
	if err != nil {
		// Forget where it came from, so the next search downloads it again.
		s.db.ExecContext(ctx, "DELETE FROM nzb_offers WHERE hash=?", c.r.Hash)
		return false, &remote.Outage{Message: "The release's NZB file has to be downloaded again."}
	}
	theirs, err := m.AddUsenet(ctx, c.r.Title, b)
	if err != nil {
		return false, err
	}
	_, err = s.db.ExecContext(ctx, "UPDATE nzbs SET remote=? WHERE hash=?", theirs, c.r.Hash)
	return true, errors.Join(err, s.count(ctx, c))
}

// slow reports whether a release would take a while to show up once it's added. While one is on its
// way, nothing else may be added for the same thing through such a mount: each would look missing
// too, and they'd all end up in the debrid account.
func (t *tools) slow(c *candidate) bool {
	d := c.service
	if d == nil && len(c.untried) > 0 {
		d = c.untried[0]
	}
	if d == nil {
		return false
	}
	p, ok := t.reach(d.Type, c.r.Hash).(adapter.Patient)
	return ok && p.Patience() > 0
}

// late reports whether a release was added but takes a while to show up. Only what shows up at
// once can be tried meanwhile.
func late(err error, trouble **remote.Outage) bool {
	var out *remote.Outage
	if !errors.As(err, &out) || !out.Late {
		return false
	}
	*trouble = out
	return true
}
