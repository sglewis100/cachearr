package debrid

import (
	"context"
	"fmt"
	"strings"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

type torbox struct{ service }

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
			c := adapter.Cached{}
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

// Holds looks through the account's torrents. The list comes in pages of up to 1,000.
func (t *torbox) Holds(ctx context.Context, hash string) (bool, error) {
	const page = 1000
	for from := 0; from < 100*page; from += page {
		var r struct {
			Success bool `json:"success"`
			Data    []struct {
				Hash string `json:"hash"`
			} `json:"data"`
		}
		if err := t.c.Need(t.c.get(ctx, fmt.Sprintf("/v1/api/torrents/mylist?bypass_cache=true&limit=%d&offset=%d", page, from), &r)); err != nil {
			return false, err
		}
		if !r.Success {
			return false, &remote.Outage{Message: "TorBox couldn't list what's in the account."}
		}
		for _, x := range r.Data {
			if strings.EqualFold(x.Hash, hash) {
				return true, nil
			}
		}
		if len(r.Data) < page {
			return false, nil
		}
	}
	return false, &remote.Outage{Message: "TorBox's list never ended."}
}
