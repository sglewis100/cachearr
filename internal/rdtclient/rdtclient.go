// Package rdtclient adds cached releases through rdt-client and finds them in a mount of the debrid service.
package rdtclient

import (
	"context"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/files"
	"cachearr/internal/release"
	"cachearr/internal/remote"
)

func Register(r *adapter.Registry) {
	r.Register(adapter.Definition{Kind: adapter.Mount, Type: "rdtclient", Name: "rdt-client", Description: "Adds cached releases to one debrid account. Needs a mount of that account, such as rclone's or Zurg's.",
		Fields: []adapter.Field{
			{Key: "url", Label: "Address", Type: adapter.URL, Required: true, Default: "http://rdtclient:6500"},
			{Key: "username", Label: "Username", Type: adapter.Text, Help: "The one you sign in to rdt-client with. Leave it empty if sign-in is off there."},
			{Key: "password", Label: "Password", Type: adapter.Secret},
			{Key: "service", Label: "Debrid service it uses", Type: adapter.Select, Required: true, Default: "realdebrid", Options: []adapter.Option{{Value: "realdebrid", Label: "Real-Debrid"}, {Value: "alldebrid", Label: "AllDebrid"}, {Value: "torbox", Label: "TorBox"}}},
			{Key: "mount_path", Label: "Mount folder", Type: adapter.Folder, Required: true, Default: "/mounts/realdebrid", Help: "The folder that shows your debrid account's files, as the Cachearr container sees it. Your media server must see it at this same path."},
		},
		New: func(v adapter.Values) (adapter.Service, error) {
			c := remote.New("rdt-client", v["url"], true, nil)
			c.HTTP.Jar, _ = cookiejar.New(nil)
			return &client{c: c, user: v["username"], pass: v["password"], service: v["service"], root: filepath.Clean(v["mount_path"]), Wait: 45 * time.Second, Pause: 2 * time.Second}, nil
		}})
}

type client struct {
	c                         *remote.Client
	user, pass, service, root string
	Wait, Pause               time.Duration // how long a release may take to be ready before it counts as not cached

	mu     sync.Mutex
	signed bool
}

func (r *client) Root() string               { return r.root }
func (r *client) Serves(service string) bool { return service == r.service }

// Patience is for TorBox, whose own WebDAV is what gets mounted and only shows new items after a while.
// It matches that of Cachearr's own support for that mount.
func (r *client) Patience() time.Duration {
	if r.service == "torbox" {
		return 50 * time.Minute
	}
	return 0
}

func (r *client) signIn(ctx context.Context) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.signed || r.user == "" {
		return 200, nil
	}
	res, _, err := r.c.Raw(ctx, "POST", "/Api/Authentication/Login", map[string]string{"userName": r.user, "password": r.pass}, 1<<20)
	if err != nil {
		return 0, err
	}
	r.signed = res.StatusCode == 200
	return res.StatusCode, nil
}

type torrent struct {
	ID     string     `json:"torrentId"`
	Hash   string     `json:"hash"`
	Name   string     `json:"rdName"`
	Status *int       `json:"rdStatus"`
	Error  string     `json:"error"`
	Since  *time.Time `json:"rdAdded"`
}

// What rdt-client calls the states of a torrent.
const (
	downloading = 3
	finished    = 4
	failed      = 99
)

func (t *torrent) is(status int) bool { return t.Status != nil && *t.Status == status }

func (r *client) list(ctx context.Context) ([]torrent, int, error) {
	if status, err := r.signIn(ctx); err != nil || status != 200 {
		return nil, status, err
	}
	var l []torrent
	status, err := r.c.JSON(ctx, "GET", "/Api/Torrents", nil, &l)
	return l, status, err
}

func (r *client) need(status int, err error) error {
	if err == nil && (status == 400 || status == 401) {
		return &remote.Outage{Message: "rdt-client didn't accept the username and password."}
	}
	return r.c.Need(status, err)
}

func (r *client) find(ctx context.Context, hash string) (*torrent, error) {
	l, status, err := r.list(ctx)
	if err := r.need(status, err); err != nil {
		return nil, err
	}
	for n := range l {
		if strings.EqualFold(l[n].Hash, hash) {
			return &l[n], nil
		}
	}
	return nil, nil
}

func (r *client) Check(ctx context.Context) adapter.Health {
	l, status, err := r.list(ctx)
	switch {
	case err != nil:
	case status == 400 || status == 401:
		return remote.Failed("rdt-client didn't accept the username and password.", "Use the ones you sign in to rdt-client with.")
	case status == 402:
		return remote.Failed("rdt-client isn't set up yet.", "Open rdt-client and create its account first.")
	}
	if h, bad := r.c.Problem(status, err); bad {
		return h
	}
	if status != 200 {
		return remote.Failed("That address doesn't answer like rdt-client.", "Check the address. rdt-client usually uses port 6500.")
	}
	if !filepath.IsAbs(r.root) {
		return remote.Failed("The mount folder must be a full path.", "Start it with /.")
	}
	names, err := files.List(ctx, r.root)
	if err != nil {
		return remote.Failed("Connected, but Cachearr can't see the mount folder.", "Check that your debrid mount is mapped into the Cachearr container.")
	}
	h := adapter.Health{State: adapter.OK, Message: "Connected", Details: []adapter.Detail{{Label: "Items", Value: fmt.Sprint(len(l))}, {Label: "Folders in the mount", Value: fmt.Sprint(len(names))}}}
	if len(names) == 0 {
		h.State, h.Message, h.Fix = adapter.Warning, "Connected, but the mount is empty.", "This is normal if your debrid account is empty. Otherwise, check that the mount is running."
	}
	return h
}

// Find returns the release's folder in the mount: at the top, or inside a folder such as __all__ or torrents.
func (r *client) Find(ctx context.Context, hash, _ string, _ bool) (string, error) {
	t, err := r.find(ctx, hash)
	if err != nil || t == nil || !t.is(finished) || t.Name == "" || filepath.Base(t.Name) != t.Name {
		return "", err
	}
	top, err := files.List(ctx, r.root)
	if err != nil {
		return "", nil // whoever waits for it says so
	}
	if slices.Contains(top, t.Name) {
		return filepath.Join(r.root, t.Name), nil
	}
	if len(top) > 30 { // releases, then, not a few folders of them
		return "", nil
	}
	slices.Sort(top) // __all__ comes before the rest
	for _, dir := range top {
		if names, err := files.List(ctx, filepath.Join(r.root, dir)); err == nil && slices.Contains(names, t.Name) {
			return filepath.Join(r.root, dir, t.Name), nil
		}
	}
	return "", nil
}

// Add gives rdt-client a release and sees whether it's ready at once, which means it was cached. If it
// isn't, what was just added is taken away again. Anything that was there before is left alone.
func (r *client) Add(ctx context.Context, service, hash, title string) error {
	if !r.Serves(service) || release.Hash(hash) == "" {
		return &adapter.Refused{Message: "rdt-client can't add this release."}
	}
	old, err := r.find(ctx, hash)
	if err != nil {
		return err
	}
	began := time.Now()
	if old == nil {
		body := map[string]any{"magnetLink": "magnet:?xt=urn:btih:" + hash + "&dn=" + url.QueryEscape(title),
			"torrent": map[string]any{"category": "cachearr", "hostDownloadAction": 1, "finishedAction": 0, "downloadAction": 0, "downloadClient": 0, "torrentRetryAttempts": 0, "downloadRetryAttempts": 0}}
		if err := r.need(r.c.JSON(ctx, "POST", "/Api/Torrents/UploadMagnet", body, nil)); err != nil {
			return err
		}
	}
	loading := 0
	for {
		t, err := r.find(ctx, hash)
		if err != nil {
			if old == nil {
				r.undo(ctx, hash, began)
			}
			return err
		}
		if t != nil {
			if t.is(finished) {
				return nil
			}
			if t.is(downloading) { // seen twice, since a cached one can pass through this
				loading++
			}
			if t.is(failed) || t.Error != "" || loading >= 2 {
				break
			}
		}
		if time.Since(began) > r.Wait {
			break
		}
		select {
		case <-ctx.Done():
			if old == nil {
				r.undo(ctx, hash, began)
			}
			return ctx.Err()
		case <-time.After(r.Pause):
		}
	}
	if old == nil {
		if err := r.undo(ctx, hash, began); err != nil {
			return err
		}
	}
	return &adapter.Refused{Message: "It isn't cached.", Uncached: true}
}

// undo removes what Add just added.
func (r *client) undo(ctx context.Context, hash string, began time.Time) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	t, err := r.find(ctx, hash)
	if err != nil || t == nil {
		return err
	}
	// Some services return something the user already had. That must stay in the account.
	mine := t.Since == nil || t.Since.After(began.Add(-2*time.Minute))
	res, _, err := r.c.Raw(ctx, http.MethodPost, "/Api/Torrents/Delete/"+url.PathEscape(t.ID), map[string]bool{"deleteData": true, "deleteRdTorrent": mine, "deleteLocalFiles": false}, 1<<20)
	status := 0
	if res != nil {
		status = res.StatusCode
	}
	return r.need(status, err)
}
