// Package decypharr adds cached releases through Decypharr and finds them in its mount.
package decypharr

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/files"
	"cachearr/internal/release"
	"cachearr/internal/remote"
)

const all = "__all__" // Decypharr's folder of everything

func Register(r *adapter.Registry) {
	registerUsenet(r)
	r.Register(adapter.Definition{Kind: adapter.Mount, Type: "decypharr", Name: "Decypharr", Description: "Adds cached releases to your debrid account and shows them as files.",
		Fields: []adapter.Field{
			{Key: "url", Label: "Address", Type: adapter.URL, Required: true, Default: "http://decypharr:8282"},
			{Key: "token", Label: "API token", Type: adapter.Secret, Help: "In Decypharr, open Settings, then Auth. Leave empty if sign-in is off there."},
			{Key: "mount_path", Label: "Mount folder", Type: adapter.Folder, Required: true, Default: "/mounts/torbox", Help: "The folder that contains __all__, as the Cachearr container sees it. Your media server must see it at this same path."},
			{Key: "torbox", Label: "TorBox's name in Decypharr", Type: adapter.Text, Help: "Usually torbox. It's the name shown in Decypharr's debrid settings. Leave it empty if this Decypharr doesn't use TorBox."},
			{Key: "realdebrid", Label: "Real-Debrid's name in Decypharr", Type: adapter.Text, Help: "Usually realdebrid. Leave it empty if this Decypharr doesn't use Real-Debrid."},
			{Key: "alldebrid", Label: "AllDebrid's name in Decypharr", Type: adapter.Text, Help: "Usually alldebrid. Leave it empty if this Decypharr doesn't use AllDebrid."},
		},
		New: func(v adapter.Values) (adapter.Service, error) {
			c := remote.New("Decypharr", v["url"], true, remote.Bearer(v["token"]))
			slow := *c
			slow.HTTP = &http.Client{Timeout: 2 * time.Minute, CheckRedirect: c.HTTP.CheckRedirect} // adding waits for the debrid service
			return &client{c, &slow, filepath.Clean(v["mount_path"]), map[string]string{"torbox": v["torbox"], "realdebrid": v["realdebrid"], "alldebrid": v["alldebrid"]}, 4 * time.Second}, nil
		}})
}

type client struct {
	c     *remote.Client
	slow  *remote.Client
	mount string
	names map[string]string // what Decypharr calls each service
	pause time.Duration     // before asking again for something just added
}

func (d *client) Serves(service string) bool { return d.names[service] != "" }

func (d *client) Root() string { return filepath.Join(d.mount, all) }

type listing struct {
	Entries []struct {
		Name string `json:"name"`
		Hash string `json:"info_hash"`
		Dir  bool   `json:"is_dir"`
		On   string `json:"active_debrid"`
	} `json:"entries"`
	Pages int `json:"total_pages"`
	Total int `json:"total"`
}

func (d *client) list(ctx context.Context, search string, page int) (*listing, error) {
	var l listing
	q := url.Values{"limit": {"100"}, "page": {fmt.Sprint(page)}, "search": {search}}
	return &l, d.c.Need(d.c.JSON(ctx, "GET", "/api/browse/"+all+"?"+q.Encode(), nil, &l))
}

func (d *client) Check(ctx context.Context) adapter.Health {
	var l listing
	status, err := d.c.JSON(ctx, "GET", "/api/browse/"+all+"?limit=1", nil, &l)
	if status == 401 {
		return remote.Failed("Decypharr didn't accept the API token.", "Copy it again from Decypharr's settings, under Auth.")
	}
	if h, bad := d.c.Problem(status, err); bad {
		return h
	}
	if status != 200 {
		return remote.Failed("That address doesn't answer like Decypharr.", "Check the address, and that Decypharr is version 2 or newer.")
	}
	if d.names["torbox"] == "" && d.names["realdebrid"] == "" && d.names["alldebrid"] == "" {
		return remote.Failed("Connected, but no debrid service is named here.", "Enter your debrid service's name as Decypharr shows it.")
	}
	if !filepath.IsAbs(d.mount) {
		return remote.Failed("The mount folder must be a full path.", "Start it with /.")
	}
	names, err := files.List(ctx, d.Root())
	if err != nil {
		return remote.Failed("Connected, but Cachearr can't see the mount folder.", "Check that Decypharr's mount is mapped into the Cachearr container, and that this folder contains __all__.")
	}
	h := adapter.Health{State: adapter.OK, Message: "Connected", Details: []adapter.Detail{{Label: "Items", Value: fmt.Sprint(l.Total)}, {Label: "Folders in the mount", Value: fmt.Sprint(len(names))}}}
	if len(names) == 0 && l.Total > 0 {
		h.State, h.Message, h.Fix = adapter.Warning, "Connected, but the mount is empty.", "This is normal for a minute or two after Decypharr starts. If it lasts, restart Decypharr and then Cachearr."
	}
	return h
}

// Find searches by one distinctive word first, because a full listing can be long.
func (d *client) Find(ctx context.Context, hash, title string, thorough bool) (string, error) {
	dir, _, err := d.find(ctx, hash, title, thorough)
	return dir, err
}

func (d *client) Locate(ctx context.Context, hash, title string) (string, string, error) {
	dir, on, err := d.find(ctx, hash, title, true)
	for typ, name := range d.names {
		if on != "" && strings.EqualFold(name, on) {
			return dir, typ, err
		}
	}
	return dir, "", err
}

// Identify looks up what's in a folder of the mount.
func (d *client) Identify(ctx context.Context, folder string) (string, string, error) {
	l, err := d.list(ctx, folder, 1)
	if err != nil {
		return "", "", err
	}
	for _, e := range l.Entries {
		if e.Dir && e.Name == folder && e.Hash != "" {
			for typ, name := range d.names {
				if name != "" && strings.EqualFold(name, e.On) {
					return strings.ToLower(e.Hash), typ, nil
				}
			}
		}
	}
	return "", "", nil
}

// leftover reports whether an item belongs to a debrid service that was taken out of Decypharr. It goes on
// listing those, but they can't be read. Beside __all__ there's a folder for each service that's in use.
// Only a folder's listing counts: asked for one item, Decypharr finds it under every folder.
func (d *client) leftover(ctx context.Context, item, on string) (bool, error) {
	known, folders := on == "", 0
	beside, err := files.List(ctx, d.mount)
	if err != nil {
		return false, &remote.Outage{Message: "The mount can't be read."}
	}
	for _, name := range d.names {
		if name == "" {
			continue
		}
		known = known || strings.EqualFold(name, on)
		if !slices.Contains(beside, name) {
			continue
		}
		items, err := files.List(ctx, filepath.Join(d.mount, name))
		if err != nil {
			return false, &remote.Outage{Message: "The mount can't be read."}
		}
		if slices.Contains(items, item) {
			return false, nil
		}
		folders++
	}
	return !known || folders > 0, nil
}

func (d *client) find(ctx context.Context, hash, title string, thorough bool) (dir, on string, _ error) {
	word := ""
	for _, w := range strings.FieldsFunc(title, func(r rune) bool {
		return r < 128 && !('a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9')
	}) {
		if len(w) > len(word) {
			word = w
		}
	}
	for _, search := range []string{word, ""} {
		if search == "" && word != "" && !thorough {
			break
		}
		for page := 1; page <= 200; page++ {
			l, err := d.list(ctx, search, page)
			if err != nil {
				return "", "", err
			}
			for _, e := range l.Entries {
				if e.Dir && strings.EqualFold(e.Hash, hash) && filepath.Base(e.Name) == e.Name {
					if gone, err := d.leftover(ctx, e.Name, e.On); err != nil || gone {
						return "", "", err
					}
					return filepath.Join(d.Root(), e.Name), e.On, nil
				}
			}
			if page >= l.Pages {
				break
			}
		}
	}
	return "", "", nil
}

var (
	// Problems with the service or account, which aren't the release's fault.
	trouble = regexp.MustCompile(`(?i)\b(429|401|403|5\d\d|rate|limit|slots?|timeout|timed out|deadline|connection|unauthori[sz]ed|token|too many|no debrid|not found in config)\b`)
	policy  = regexp.MustCompile(`(?i)\b(dmca|copyright\w*|infring\w*|takedown|blacklisted|policy|prohibited|legal reasons)\b`)
	absent  = regexp.MustCompile(`(?i)(torrent not cached|torrent not found|recently proven not cached)`)
	early   = regexp.MustCompile(`(?i)\bAPI error: Status: 404\b`)
	unknown = regexp.MustCompile(`(?i)no debrid clients available`)
)

// addTries is how often to ask again, waiting twice as long each time.
const addTries = 3

func (d *client) Add(ctx context.Context, service, hash, title string) error {
	name := d.names[service]
	if name == "" {
		return &remote.Outage{Message: "Decypharr isn't set up for this debrid service."}
	}
	if release.Hash(hash) == "" {
		return &adapter.Refused{Message: "The release has no valid hash."}
	}
	magnet := "magnet:?xt=urn:btih:" + hash + "&dn=" + url.QueryEscape(title)
	type answer struct {
		Error string `json:"error"`
	}
	var out []answer
	// No downloadUncached field: Decypharr then refuses anything that isn't cached.
	for try := 0; ; try++ {
		out = nil
		if err := d.c.Need(d.slow.JSON(ctx, "POST", "/api/add", remote.Form{"arr": "cachearr", "action": "none", "debrid": name, "urls": magnet}, &out)); err != nil {
			return err
		}
		// TorBox can accept a release and not know it yet a moment later. By then it has it, so asking again adds no second copy.
		if try == addTries || !slices.ContainsFunc(out, func(r answer) bool { return early.MatchString(r.Error) }) {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d.pause << try):
		}
	}
	for _, r := range out {
		switch {
		case r.Error == "":
		case absent.MatchString(r.Error): // first, because these also carry the release's name. AllDebrid's refusals show up as "not found".
			return &adapter.Refused{Message: "It isn't cached.", Uncached: true}
		case unknown.MatchString(r.Error):
			return &remote.Outage{Message: "Decypharr has no debrid service called " + name + ". Check the name under Services."}
		case policy.MatchString(r.Error):
			return &adapter.Refused{Message: "The debrid service doesn't allow this release.", Forever: true}
		case trouble.MatchString(r.Error):
			return &remote.Outage{Message: "Decypharr couldn't add it because of a problem with the debrid service."}
		default:
			if early.MatchString(r.Error) {
				return &adapter.Refused{Message: "TorBox had trouble with it for a moment. It can be tried again.", Passing: true}
			}
			return &adapter.Refused{Message: "Decypharr couldn't add it. It may no longer be cached."}
		}
	}
	return nil
}
