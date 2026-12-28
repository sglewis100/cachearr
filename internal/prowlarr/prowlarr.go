// Package prowlarr searches the user's indexers through Prowlarr.
package prowlarr

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/release"
	"cachearr/internal/remote"
)

func Register(r *adapter.Registry) {
	r.Register(adapter.Definition{Kind: adapter.Indexer, Type: "prowlarr", Name: "Prowlarr", Description: "Searches all the indexers you've set up in Prowlarr.",
		Fields: []adapter.Field{
			{Key: "url", Label: "Address", Type: adapter.URL, Required: true, Default: "http://prowlarr:9696"},
			{Key: "api_key", Label: "API key", Type: adapter.Secret, Required: true, Help: "In Prowlarr, open Settings, then General."},
		},
		New: func(v adapter.Values) (adapter.Service, error) {
			key := v["api_key"]
			c := remote.New("Prowlarr", v["url"], true, func(r *http.Request) { r.Header.Set("X-Api-Key", key) })
			slow := *c.HTTP
			slow.Timeout = 100 * time.Second // it waits for its slowest indexer
			s := *c
			s.HTTP = &slow
			return &client{c, &s}, nil
		}})
}

type client struct{ c, slow *remote.Client }

// tally counts indexers that are on, and those that aren't paused after failures.
type tally struct{ on, up int }

// working counts the indexers for torrents and for Usenet.
func (p *client) working(ctx context.Context) (torrent, usenet tally, err error) {
	var list []struct {
		ID       int    `json:"id"`
		Enable   bool   `json:"enable"`
		Protocol string `json:"protocol"`
	}
	if err := p.c.Need(p.c.JSON(ctx, "GET", "/api/v1/indexer", nil, &list)); err != nil {
		return torrent, usenet, err
	}
	var paused []struct {
		ID    int       `json:"indexerId"`
		Until time.Time `json:"disabledTill"`
	}
	if err := p.c.Need(p.c.JSON(ctx, "GET", "/api/v1/indexerstatus", nil, &paused)); err != nil {
		return torrent, usenet, err
	}
	off := map[int]bool{}
	for _, x := range paused {
		off[x.ID] = x.Until.After(time.Now())
	}
	for _, i := range list {
		x := &torrent
		if i.Protocol == "usenet" {
			x = &usenet
		} else if i.Protocol != "torrent" {
			continue
		}
		if i.Enable {
			x.on++
			if !off[i.ID] {
				x.up++
			}
		}
	}
	return torrent, usenet, nil
}

func (p *client) Check(ctx context.Context) adapter.Health {
	var st struct {
		Version string `json:"version"`
		App     string `json:"appName"`
	}
	status, err := p.c.JSON(ctx, "GET", "/api/v1/system/status", nil, &st)
	if h, bad := p.c.Problem(status, err); bad {
		return h
	}
	if status != 200 || st.App != "Prowlarr" {
		return remote.Failed("That address doesn't answer like Prowlarr.", "Check the address. If Prowlarr uses a URL base, include it.")
	}
	torrent, usenet, err := p.working(ctx)
	if err != nil {
		return remote.Failed("Prowlarr didn't list its indexers.", "Test again in a minute.")
	}
	h := adapter.Health{State: adapter.OK, Message: "Connected", Details: []adapter.Detail{{Label: "Version", Value: st.Version}, {Label: "Torrent indexers working", Value: fmt.Sprintf("%d of %d", torrent.up, torrent.on)}}}
	if usenet.on > 0 {
		h.Details = append(h.Details, adapter.Detail{Label: "Usenet indexers working", Value: fmt.Sprintf("%d of %d", usenet.up, usenet.on)})
	}
	if torrent.up+usenet.up == 0 {
		h.State, h.Message, h.Fix = adapter.Warning, "Connected, but no indexer is working.", "Open Prowlarr to add an indexer or see what's wrong."
	}
	return h
}

func (p *client) SearchMovie(ctx context.Context, m *adapter.Movie, usenet bool) ([]adapter.Release, error) {
	return p.search(ctx, fmt.Sprintf("%s %d", plain(m.Title), m.Year), "2000", usenet)
}

func (p *client) SearchTV(ctx context.Context, words string, usenet bool) ([]adapter.Release, error) {
	return p.search(ctx, plain(words), "5000", usenet)
}

// plain keeps only words, which indexers handle best.
func plain(s string) string {
	return strings.Join(strings.FieldsFunc(strings.NewReplacer("'", "", "’", "", "&", " ").Replace(s), func(r rune) bool { return strings.ContainsRune(" :;,.!?-–—/\\()[]\"*", r) }), " ")
}

func (p *client) search(ctx context.Context, words, category string, usenet bool) ([]adapter.Release, error) {
	torrent, nzb, err := p.working(ctx)
	if err != nil {
		return nil, err
	}
	if torrent.up == 0 && !(usenet && nzb.up > 0) {
		return nil, &remote.Outage{Message: "No torrent indexer is working in Prowlarr right now."}
	}
	var all []struct {
		Title    string `json:"title"`
		Size     int64  `json:"size"`
		Hash     string `json:"infoHash"`
		Magnet   string `json:"magnetUrl"`
		Download string `json:"downloadUrl"`
		Indexer  string `json:"indexer"`
		Protocol string `json:"protocol"`
		GUID     string `json:"guid"`
		Seeders  int    `json:"seeders"`
		TMDB     int    `json:"tmdbId"`
		IMDB     int    `json:"imdbId"`
		TVDB     int    `json:"tvdbId"`
	}
	q := url.Values{"query": {words}, "type": {"search"}, "categories": {category}, "limit": {"500"}}
	if err := p.slow.Need(p.slow.JSON(ctx, "GET", "/api/v1/search?"+q.Encode(), nil, &all)); err != nil {
		return nil, err
	}
	out := []adapter.Release{}
	for _, r := range all {
		if r.Protocol == "usenet" && usenet && r.Title != "" && r.Download != "" {
			id := r.GUID
			if id == "" {
				id = fmt.Sprint(r.Title, " ", r.Size)
			}
			sum := sha256.Sum256([]byte(r.Indexer + "\n" + id)) // hashed, because it can contain a key
			out = append(out, adapter.Release{Title: r.Title, Link: r.Download, Indexer: r.Indexer, Size: r.Size, TMDB: r.TMDB, IMDB: r.IMDB, TVDB: r.TVDB, Usenet: true, Source: hex.EncodeToString(sum[:])})
		}
		if r.Protocol != "torrent" || r.Title == "" {
			continue
		}
		x := adapter.Release{Title: r.Title, Hash: release.Hash(r.Hash), Link: r.Magnet, Indexer: r.Indexer, Size: r.Size, Seeders: r.Seeders, TMDB: r.TMDB, IMDB: r.IMDB, TVDB: r.TVDB}
		if x.Link == "" {
			x.Link = r.Download
		}
		if x.Hash == "" {
			x.Hash = release.MagnetHash(x.Link)
		}
		out = append(out, x)
	}
	return out, nil
}

// fetch downloads what a result links to. Only Prowlarr's own address is ever contacted.
func (p *client) fetch(ctx context.Context, r *adapter.Release, limit int64) (*http.Response, []byte, error) {
	base, err1 := url.Parse(p.c.Base)
	u, err2 := url.Parse(r.Link)
	if err1 != nil || err2 != nil || r.Link == "" || u.Host != base.Host || !strings.HasPrefix(u.Path, base.Path) {
		return nil, nil, errors.New("the indexer gave no usable link")
	}
	return p.c.Raw(ctx, "GET", strings.TrimPrefix(u.EscapedPath(), base.EscapedPath())+"?"+u.RawQuery, nil, limit)
}

func (p *client) NZB(ctx context.Context, r *adapter.Release) ([]byte, error) {
	res, b, err := p.fetch(ctx, r, 95<<20) // TorBox takes files under 100 MB
	if err == nil && res.StatusCode != 200 {
		err = errors.New("the indexer didn't provide the file")
	}
	return b, err
}

// Resolve asks Prowlarr for the torrent.
func (p *client) Resolve(ctx context.Context, r *adapter.Release) error {
	res, b, err := p.fetch(ctx, r, 8<<20)
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		if r.Hash = release.MagnetHash(res.Header.Get("Location")); r.Hash != "" {
			return nil
		}
	}
	if res.StatusCode != 200 {
		return errors.New("the indexer didn't provide the torrent")
	}
	r.Hash, err = release.TorrentHash(b)
	return err
}
