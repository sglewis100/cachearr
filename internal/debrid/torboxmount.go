package debrid

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/files"
	"cachearr/internal/release"
	"cachearr/internal/remote"
)

// torboxMount adds releases through TorBox itself, and finds them in a mount of TorBox's own WebDAV.
// It's the way to use Usenet releases, which Decypharr can't add to TorBox.
type torboxMount struct {
	c, slow  *client
	root     string
	torrents bool
	daily    int
	pause    time.Duration // before asking again for something TorBox doesn't know yet
}

// RegisterMount adds TorBox's own mount. Override is as for Register.
func RegisterMount(r *adapter.Registry, override map[string]string) {
	base := Addresses["torbox"]
	if o := override["torbox"]; o != "" {
		base = o
	}
	r.Register(adapter.Definition{Kind: adapter.Mount, Type: "torbox_mount", Name: "TorBox WebDAV", Description: "Adds cached Usenet releases straight to TorBox. Needs an rclone mount of TorBox's WebDAV.", Capabilities: []adapter.Capability{adapter.Usenet},
		Fields: []adapter.Field{
			{Key: "api_key", Label: "TorBox API key", Type: adapter.Secret, Required: true, Help: "The same key as under Debrid services.", Link: "https://torbox.app/settings"},
			{Key: "mount_path", Label: "Mount folder", Type: adapter.Folder, Required: true, Default: "/mounts/torbox-webdav", Help: "Where rclone mounts webdav.torbox.app, as the Cachearr container sees it. Your media server must see it at this same path. Make the mount read-only, because deleting one file there deletes the whole release from TorBox."},
			{Key: "daily", Label: "NZB files to download a day", Type: adapter.Number, Default: "50", Help: "Cachearr has to download a release's NZB file from the indexer to find out if it's cached. Many indexers limit that. Enter 0 to stop using Usenet."},
			{Key: "torrents", Label: "Also use this mount for torrents", Type: adapter.Bool, Default: "false"},
		},
		New: func(v adapter.Values) (adapter.Service, error) {
			c := remote.New("TorBox", base, false, remote.Bearer(v["api_key"]))
			slow := *c
			slow.HTTP = &http.Client{Timeout: 2 * time.Minute, CheckRedirect: c.HTTP.CheckRedirect}
			daily, _ := strconv.Atoi(v["daily"])
			return &torboxMount{&client{c}, &client{&slow}, filepath.Clean(v["mount_path"]), v["torrents"] == "true", daily, 2 * time.Second}, nil
		}})
}

func (t *torboxMount) Root() string                     { return t.root }
func (t *torboxMount) Serves(service string) bool       { return t.torrents && service == "torbox" }
func (t *torboxMount) ServesUsenet(service string) bool { return t.daily > 0 && service == "torbox" }
func (t *torboxMount) Daily() int                       { return t.daily }

// Patience allows for TorBox refreshing its WebDAV every 15 minutes, and for rclone's own memory of it.
func (t *torboxMount) Patience() time.Duration { return 50 * time.Minute }

func (t *torboxMount) Check(ctx context.Context) adapter.Health {
	h := checkTorBox(ctx, t.c)
	if h.State == adapter.Failed {
		return h
	}
	if !filepath.IsAbs(t.root) {
		return failed("The mount folder must be a full path.", "Start it with /.")
	}
	names, err := files.List(ctx, t.root)
	if err != nil {
		return failed("Connected, but Cachearr can't see the mount folder.", "Check that rclone's mount of TorBox is mapped into the Cachearr container.")
	}
	h.Details = append(h.Details, adapter.Detail{Label: "Folders in the mount", Value: fmt.Sprint(len(names))})
	if len(names) == 0 && h.State == adapter.OK {
		h.State, h.Message, h.Fix = adapter.Warning, "Connected, but the mount is empty.", "This is normal if your TorBox account is empty. Otherwise, check that rclone is running."
	}
	return h
}

// Find looks the release up in the account, then for its folder in the mount.
func (t *torboxMount) Find(ctx context.Context, hash, _ string, _ bool) (string, error) {
	x, err := t.c.item(ctx, hash)
	if err != nil || x == nil {
		return "", err
	}
	names, err := files.List(ctx, t.root)
	if err != nil {
		return "", nil // whoever waits for it says so
	}
	try := []string{x.Name}
	for _, f := range x.Files {
		if first, _, ok := strings.Cut(strings.TrimPrefix(f.Name, "/"), "/"); ok {
			try = append([]string{first}, try...)
			break
		}
	}
	for _, n := range try {
		if n != "" && filepath.Base(n) == n && slices.Contains(names, n) {
			return filepath.Join(t.root, n), nil
		}
	}
	return "", nil
}

type added struct {
	Success bool   `json:"success"`
	Error   string `json:"error"`
	Data    *struct {
		Hash string `json:"hash"`
	} `json:"data"`
}

// create asks for something to be added, but only if it's cached.
func (t *torboxMount) create(ctx context.Context, path string, body any) (string, error) {
	var r added
	status, err := t.slow.JSON(ctx, "POST", path, body, &r)
	// TorBox can say it doesn't know something it has just accepted, and does a moment later.
	for try := 0; try < 3 && status == 404; try++ {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(t.pause << try):
		}
		r = added{}
		status, err = t.slow.JSON(ctx, "POST", path, body, &r)
	}
	if status == 404 {
		return "", &adapter.Refused{Message: "TorBox had trouble with it for a moment. It can be tried again.", Passing: true}
	}
	switch r.Error {
	case "DOWNLOAD_NOT_CACHED":
		return "", &adapter.Refused{Message: "It isn't cached.", Uncached: true}
	case "ITEM_NOT_ALLOWED":
		return "", &adapter.Refused{Message: "TorBox doesn't allow this release.", Forever: true}
	case "BOZO_NZB", "BOZO_TORRENT", "DOWNLOAD_TOO_LARGE", "TOO_MUCH_DATA":
		return "", &adapter.Refused{Message: "TorBox can't use this release."}
	case "PLAN_RESTRICTED_FEATURE":
		return "", &remote.Outage{Message: "Your TorBox plan doesn't include this."}
	case "MONTHLY_LIMIT", "COOLDOWN_LIMIT", "ACTIVE_LIMIT":
		return "", &remote.Outage{Message: "Your TorBox account has reached a limit."}
	}
	if err := t.c.Need(status, err); err != nil {
		return "", err
	}
	if !r.Success || r.Data == nil {
		return "", &remote.Outage{Message: "TorBox couldn't add the release."}
	}
	return strings.ToLower(r.Data.Hash), nil
}

func (t *torboxMount) Add(ctx context.Context, service, hash, title string) error {
	if !t.Serves(service) || release.Hash(hash) == "" {
		return &adapter.Refused{Message: "This mount can't add the release."}
	}
	_, err := t.create(ctx, "/v1/api/torrents/createtorrent", remote.Form{"magnet": "magnet:?xt=urn:btih:" + hash + "&dn=" + url.QueryEscape(title), "add_only_if_cached": "true"})
	return err
}

func (t *torboxMount) AddUsenet(ctx context.Context, title string, nzb []byte) (string, error) {
	return t.create(ctx, "/v1/api/usenet/createusenetdownload", remote.Upload{Form: remote.Form{"name": title, "add_only_if_cached": "true"}, Name: files.Name(title) + ".nzb", File: nzb})
}
