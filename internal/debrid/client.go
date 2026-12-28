// Package debrid connects TorBox, Real-Debrid and AllDebrid.
package debrid

import (
	"context"
	"net/http"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

// Default addresses. Tests replace them with fake services.
var Addresses = map[string]string{
	"torbox":     "https://api.torbox.app",
	"realdebrid": "https://api.real-debrid.com",
	"alldebrid":  "https://api.alldebrid.com",
}

// Register adds all three services. Entries in override replace the default addresses.
func Register(r *adapter.Registry, override map[string]string) {
	key := func(help, link string) []adapter.Field {
		return []adapter.Field{{Key: "api_key", Label: "API key", Type: adapter.Secret, Required: true, Help: help, Link: link}}
	}
	add := func(typ, name, desc string, caps []adapter.Capability, fields []adapter.Field, check func(context.Context, *client) adapter.Health) {
		base := Addresses[typ]
		if o := override[typ]; o != "" {
			base = o
		}
		r.Register(adapter.Definition{Kind: adapter.Debrid, Type: typ, Name: name, Description: desc, Capabilities: caps, Fields: fields,
			New: func(v adapter.Values) (adapter.Service, error) {
				s := service{&client{remote.New(name, base, false, remote.Bearer(v["api_key"]))}, check}
				if typ == "torbox" {
					return newTorBox(s, v), nil
				}
				return &s, nil
			}})
	}
	add("torbox", "TorBox", "Checks its cache before adding. Supports torrents and Usenet.", []adapter.Capability{adapter.CacheCheck, adapter.Usenet},
		append(key("Find it in your TorBox settings.", "https://torbox.app/settings"), torboxOptions...), checkTorBox)
	add("realdebrid", "Real-Debrid", "Can't say what it has cached, so Cachearr tries the best few releases there.", nil,
		key("Find your private API token on Real-Debrid.", "https://real-debrid.com/apitoken"), checkRealDebrid)
	add("alldebrid", "AllDebrid", "Can't say what it has cached, so Cachearr tries the best few releases there.", nil,
		key("Create a key on AllDebrid's API keys page.", "https://alldebrid.com/apikeys"), checkAllDebrid)
}

type service struct {
	c     *client
	check func(context.Context, *client) adapter.Health
}

func (s *service) Check(ctx context.Context) adapter.Health { return s.check(ctx, s.c) }

// client adds account handling to the shared client.
type client struct{ *remote.Client }

func (c *client) get(ctx context.Context, path string, out any) (int, error) {
	return c.JSON(ctx, http.MethodGet, path, nil, out)
}
func (c *client) badKey() adapter.Health                               { return c.BadKey() }
func (c *client) problem(status int, err error) (adapter.Health, bool) { return c.Problem(status, err) }

var failed = remote.Failed

// account turns plan and expiry into a health result.
func (c *client) account(plan string, usable bool, expires time.Time, now time.Time) adapter.Health {
	h := adapter.Health{State: adapter.OK, Message: "Connected", Details: []adapter.Detail{{Label: "Plan", Value: plan}}}
	if !expires.IsZero() && expires.Unix() > 0 {
		h.ExpiresAt = expires.Unix()
	}
	switch left := expires.Sub(now); {
	case !usable:
		h.State, h.Message, h.Fix = adapter.Failed, "The key works, but this account has no active paid plan.", "Renew your "+c.Name+" plan to use it with Cachearr."
	case h.ExpiresAt == 0:
	case left <= 0:
		h.State, h.Message, h.Fix = adapter.Failed, "The key works, but the plan has expired.", "Renew your "+c.Name+" plan to use it with Cachearr."
	case left < 7*24*time.Hour:
		h.State, h.Message, h.Fix = adapter.Warning, "Connected, but the plan expires soon.", "Renew your "+c.Name+" plan to avoid losing files."
	}
	return h
}
