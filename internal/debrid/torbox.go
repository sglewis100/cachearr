package debrid

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"cachearr/internal/adapter"
	"cachearr/internal/release"
	"cachearr/internal/remote"
)

type torbox struct {
	service
	limits adapter.Limits
	usenet bool
}

const maxSize = "200" // GB, what TorBox's smaller paid plans allow

var torboxOptions = []adapter.Field{
	{Key: "download_limit", Label: "Download limit (GB in 30 days)", Type: adapter.Number, Help: "Counts what Cachearr adds to TorBox. Leave it empty for no limit."},
	{Key: "max_size", Label: "Max file size (GB)", Type: adapter.Number, Default: maxSize, Help: "Counts everything in a download, so a season pack counts as a whole. TorBox allows 200 GB on Essential and Standard, and 1,000 GB on Pro. Leave it empty for no limit."},
	{Key: "usenet", Label: "Usenet downloads", Type: adapter.Bool, Default: "false", Help: "Needs TorBox Pro, the TorBox WebDAV mount and a Usenet indexer in Prowlarr."},
}

func newTorBox(s service, v adapter.Values) *torbox {
	size, saved := v["max_size"]
	if !saved { // from before there was such a setting
		size = maxSize
	}
	gb := func(v string) int64 {
		n, _ := strconv.ParseInt(v, 10, 64)
		return min(n, 1e9) * 1e9
	}
	return &torbox{s, adapter.Limits{MaxSize: gb(size), Quota: gb(v["download_limit"])}, v["usenet"] == "true"}
}

func (t *torbox) Limits() adapter.Limits { return t.limits }
func (t *torbox) UsesUsenet() bool       { return t.usenet }

func (t *torbox) Check(ctx context.Context) adapter.Health {
	h := t.service.Check(ctx)
	if t.usenet && h.State == adapter.OK && slices.ContainsFunc(h.Details, func(d adapter.Detail) bool { return d.Value == "Essential" || d.Value == "Standard" }) {
		h.State, h.Message, h.Fix = adapter.Warning, "Connected, but this TorBox plan doesn't include Usenet.", "Turn off Usenet downloads here, or switch to TorBox Pro."
	}
	return h
}

// Cached looks up hashes in TorBox's cache. Releases it doesn't have are left out.
func (t *torbox) Cached(ctx context.Context, hashes []string) (map[string]adapter.Cached, error) {
	out := map[string]adapter.Cached{}
	for len(hashes) > 0 {
		n := min(len(hashes), 100)
		var r struct {
			Success bool `json:"success"`
			Data    map[string]struct {
				Size  int64 `json:"size"`
				Files []struct {
					Name string `json:"name"`
					Size int64  `json:"size"`
				} `json:"files"`
			} `json:"data"`
		}
		err := t.c.Need(t.c.get(ctx, "/v1/api/torrents/checkcached?format=object&list_files=true&hash="+strings.Join(hashes[:n], ","), &r))
		if err != nil {
			return nil, err
		}
		if !r.Success {
			return nil, &remote.Outage{Message: "TorBox couldn't check its cache."}
		}
		for h, d := range r.Data {
			c := adapter.Cached{Size: d.Size}
			for _, f := range d.Files {
				c.Files = append(c.Files, adapter.File{Name: f.Name, Size: f.Size})
			}
			if d.Size > 0 {
				out[strings.ToLower(h)] = c
			}
		}
		hashes = hashes[n:]
	}
	return out, nil
}

// CachedUsenet asks about one release by everything it may be known by.
func (t *torbox) CachedUsenet(ctx context.Context, keys []string) (*adapter.Cached, error) {
	var r struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
	}
	if err := t.c.Need(t.c.JSON(ctx, "POST", "/v1/api/usenet/checkcached?format=list&list_files=true", map[string]any{"hashes": keys}, &r)); err != nil {
		return nil, err
	}
	if !r.Success {
		return nil, &remote.Outage{Message: "TorBox couldn't check its Usenet cache."}
	}
	var list []struct {
		Size  int64 `json:"size"`
		Files []struct {
			Name string `json:"name"`
			Size int64  `json:"size"`
		} `json:"files"`
	}
	json.Unmarshal(r.Data, &list) // with nothing cached, it can be null or an empty object
	for _, x := range list {
		if x.Size <= 0 {
			continue
		}
		c := &adapter.Cached{Size: x.Size}
		for _, f := range x.Files {
			c.Files = append(c.Files, adapter.File{Name: f.Name, Size: f.Size})
		}
		return c, nil
	}
	return nil, nil
}

// Holds reports whether the account still has something.
func (t *torbox) Holds(ctx context.Context, hash string) (bool, error) {
	x, err := t.c.item(ctx, hash)
	return x != nil, err
}

type item struct {
	Hash  string   `json:"hash"`
	Also  []string `json:"alternative_hashes"`
	Name  string   `json:"name"`
	Files []struct {
		Name string `json:"name"`
	} `json:"files"`
}

// item looks through the account's torrents or Usenet downloads. The list comes in pages of up to 1,000.
func (c *client) item(ctx context.Context, hash string) (*item, error) {
	const page = 1000
	what := "torrents"
	if release.IsNZB(hash) {
		what, hash = "usenet", release.BareNZB(hash)
	}
	for from := 0; from < 100*page; from += page {
		var r struct {
			Success bool   `json:"success"`
			Data    []item `json:"data"`
		}
		if err := c.Need(c.get(ctx, fmt.Sprintf("/v1/api/%s/mylist?bypass_cache=true&limit=%d&offset=%d", what, page, from), &r)); err != nil {
			return nil, err
		}
		if !r.Success {
			return nil, &remote.Outage{Message: "TorBox couldn't list what's in the account."}
		}
		same := func(h string) bool { return strings.EqualFold(h, hash) }
		for n := range r.Data {
			if x := &r.Data[n]; same(x.Hash) || slices.ContainsFunc(x.Also, same) {
				return x, nil
			}
		}
		if len(r.Data) < page {
			return nil, nil
		}
	}
	return nil, &remote.Outage{Message: "TorBox's list never ended."}
}
