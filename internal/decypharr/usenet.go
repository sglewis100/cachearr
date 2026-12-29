package decypharr

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/files"
	"cachearr/internal/release"
	"cachearr/internal/remote"
)

const (
	posts    = "nzbs"     // Decypharr's folder of Usenet releases
	category = "cachearr" // Decypharr wants one with every file
)

func registerUsenet(r *adapter.Registry) {
	r.Register(adapter.Definition{Kind: adapter.Debrid, Type: adapter.OwnUsenet, Name: "Usenet via Decypharr", Description: "Streams releases from your own Usenet provider, which you set up in Decypharr. Separate from TorBox's Usenet.", Capabilities: []adapter.Capability{adapter.Usenet},
		Fields: []adapter.Field{
			{Key: "url", Label: "Address of Decypharr", Type: adapter.URL, Required: true, Default: "http://decypharr:8282", Help: "It can be one you already use, once your Usenet provider is entered in its settings."},
			{Key: "token", Label: "API token", Type: adapter.Secret, Help: "In Decypharr, open Settings, then Auth. Leave empty if sign-in is off there."},
			{Key: "mount_path", Label: "Mount folder", Type: adapter.Folder, Required: true, Default: "/mounts/torbox", Help: "The folder that contains nzbs, as the Cachearr container sees it. Your media server must see it at this same path."},
			{Key: "when", Label: "When to use it", Type: adapter.Select, Required: true, Default: "last", Options: []adapter.Option{{Value: "last", Label: "Only when nothing suitable is cached"}, {Value: "equal", Label: "Like cached releases, by score alone"}}, Help: "The first choice never uses it for upgrades, only for what has no working file."},
			{Key: "daily", Label: "NZB files to download a day", Type: adapter.Number, Default: "50", Help: "Many indexers limit this. Enter 0 to stop using Usenet."},
		},
		New: func(v adapter.Values) (adapter.Service, error) {
			c := remote.New("Decypharr", v["url"], true, remote.Bearer(v["token"]))
			slow := *c
			slow.HTTP = &http.Client{Timeout: 2 * time.Minute, CheckRedirect: c.HTTP.CheckRedirect}
			daily, _ := strconv.Atoi(v["daily"])
			return &provider{client: &client{c: c, slow: &slow, mount: filepath.Clean(v["mount_path"])}, token: v["token"], equal: v["when"] == "equal", daily: daily}, nil
		}})
}

// provider is the user's own Usenet provider. Decypharr takes an NZB file, checks that its pieces are
// still there, and then shows the release in its mount. It's streamed from there, not downloaded.
type provider struct {
	client *client
	token  string
	equal  bool
	daily  int
}

func (p *provider) Root() string       { return p.client.mount }
func (p *provider) Serves(string) bool { return false }
func (p *provider) ServesUsenet(service string) bool {
	return p.daily > 0 && service == adapter.OwnUsenet
}
func (p *provider) Daily() int  { return p.daily }
func (p *provider) Equal() bool { return p.equal }

// Patience is for checking the pieces. Decypharr gives up on that after 10 minutes.
func (p *provider) Patience() time.Duration { return 15 * time.Minute }

func (p *provider) Add(context.Context, string, string, string) error {
	return &adapter.Refused{Message: "This can only add Usenet releases."}
}

func (p *provider) Check(ctx context.Context) adapter.Health {
	var s struct {
		Usenet json.RawMessage `json:"usenet"`
	}
	c := p.client.c
	status, err := c.JSON(ctx, "GET", "/debug/stats", nil, &s)
	if status == 401 {
		return remote.Failed("Decypharr didn't accept the API token.", "Copy it again from Decypharr's settings, under Auth.")
	}
	if h, bad := c.Problem(status, err); bad {
		return h
	}
	if status != 200 {
		return remote.Failed("That address doesn't answer like Decypharr.", "Check the address, and that Decypharr is version 2 or newer.")
	}
	if len(s.Usenet) == 0 || string(s.Usenet) == "null" {
		return remote.Failed("Connected, but this Decypharr has no Usenet provider.", "Add your provider in Decypharr's settings, under Usenet, and restart it.")
	}
	if !filepath.IsAbs(p.client.mount) {
		return remote.Failed("The mount folder must be a full path.", "Start it with /.")
	}
	names, err := files.List(ctx, filepath.Join(p.client.mount, posts))
	if err != nil {
		return remote.Failed("Connected, but Cachearr can't see the mount folder.", "Check that Decypharr's mount is mapped into the Cachearr container, and that this folder contains nzbs.")
	}
	return adapter.Health{State: adapter.OK, Message: "Connected", Details: []adapter.Detail{{Label: "Usenet releases", Value: fmt.Sprint(len(names))}}}
}

// call uses the part of Decypharr that acts like SABnzbd. The token goes in the form, never in the address.
func (p *provider) call(ctx context.Context, form remote.Form, file *remote.Upload, out any) error {
	form["cat"] = category
	if p.token != "" {
		form["apikey"] = p.token
	}
	u := remote.Upload{Form: form}
	if file != nil {
		u.Name, u.File, u.Field = file.Name, file.File, "name"
	}
	return p.client.c.Need(p.client.slow.JSON(ctx, "POST", "/sabnzbd/api", u, out))
}

func (p *provider) AddUsenet(ctx context.Context, title string, nzb []byte) (string, error) {
	var r struct {
		Status bool     `json:"status"`
		IDs    []string `json:"nzo_ids"`
	}
	err := p.call(ctx, remote.Form{"mode": "addfile", "action": "none"}, &remote.Upload{Name: files.Name(title) + ".nzb", File: nzb}, &r)
	if err != nil {
		return "", err
	}
	if !r.Status || len(r.IDs) != 1 || r.IDs[0] == "" {
		return "", &remote.Outage{Message: "Decypharr couldn't add the Usenet release. Check that a provider is set up there."}
	}
	return strings.ToLower(r.IDs[0]), nil
}

var (
	// Decypharr's bug with some packed posts sounds like missing pieces, so it's looked for first.
	unpacked  = regexp.MustCompile(`(?i)(only partially covered|media container signature|content verification|unsupported (?:rar|archive|compression)|compressed)`)
	protected = regexp.MustCompile(`(?i)(password|encrypted)`)
	gappy     = regexp.MustCompile(`(?i)(missing|incomplete|availab|no such article|not found|\b430\b)`)
	videoless = regexp.MustCompile(`(?i)(no (?:valid |media |video |playable )*files?)`)
)

// refusal puts Decypharr's reason in plain words. What's missing stays missing, but Decypharr may
// learn to unpack more.
func refusal(why string) error {
	switch {
	case unpacked.MatchString(why):
		return &adapter.Refused{Message: "Decypharr couldn't unpack this post.", Days: 3}
	case protected.MatchString(why):
		return &adapter.Refused{Message: "This post is protected by a password.", Days: 30}
	case videoless.MatchString(why):
		return &adapter.Refused{Message: "This post has no video in it.", Days: 30}
	case gappy.MatchString(why):
		return &adapter.Refused{Message: "Your Usenet provider no longer has all of this post.", Days: 14}
	}
	return &adapter.Refused{Message: "Decypharr couldn't get this post ready."}
}

// Find looks for a release by the name Decypharr gave it. One whose pieces are missing is refused, and
// cleared from Decypharr's list of failures.
func (p *provider) Find(ctx context.Context, hash, _ string, _ bool) (string, error) {
	id := release.BareNZB(hash)
	for page := 1; page <= 200; page++ {
		var l listing
		q := url.Values{"limit": {"100"}, "page": {fmt.Sprint(page)}, "sort_by": {"mod_time"}, "sort_order": {"desc"}}
		if err := p.client.c.Need(p.client.c.JSON(ctx, "GET", "/api/browse/"+posts+"?"+q.Encode(), nil, &l)); err != nil {
			return "", err
		}
		for _, e := range l.Entries {
			if e.Dir && strings.EqualFold(e.Hash, id) && filepath.Base(e.Name) == e.Name {
				return filepath.Join(p.client.mount, posts, e.Name), nil
			}
		}
		if page >= l.Pages {
			break
		}
	}
	var r struct {
		History struct {
			Slots []struct {
				ID     string `json:"nzo_id"`
				Status string `json:"status"`
				Why    string `json:"fail_message"`
			} `json:"slots"`
		} `json:"history"`
	}
	if err := p.call(ctx, remote.Form{"mode": "history", "nzo_ids": id}, nil, &r); err != nil {
		return "", err
	}
	for _, x := range r.History.Slots {
		if strings.EqualFold(x.ID, id) && x.Status == "Failed" {
			var done struct{}
			p.call(ctx, remote.Form{"mode": "history", "name": "delete", "value": x.ID}, nil, &done) // only tidying
			return "", refusal(x.Why)
		}
	}
	return "", nil
}
