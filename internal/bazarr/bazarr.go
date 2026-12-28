// Package bazarr checks on Bazarr, which reads Cachearr's library through internal/arr.
package bazarr

import (
	"context"

	"cachearr/internal/adapter"
	"cachearr/internal/arr"
	"cachearr/internal/remote"
)

func Register(r *adapter.Registry) {
	r.Register(adapter.Definition{Kind: adapter.Subtitles, Type: "bazarr", Name: "Bazarr", Description: "Finds subtitles for everything in your library and saves them beside each video.",
		Fields: []adapter.Field{
			{Key: "url", Label: "Address", Type: adapter.URL, Required: true, Default: "http://bazarr:6767"},
			{Key: "api_key", Label: "API key", Type: adapter.Secret, Required: true, Help: "In Bazarr, under Settings, General, Security."},
			{Key: "replace", Label: "Remove subtitles when their video is replaced or removed", Type: adapter.Bool, Default: "true", Help: "Another release is often timed differently, so Bazarr then looks for subtitles that match it. Turn this off if you add your own subtitle files."},
		},
		New: func(v adapter.Values) (adapter.Service, error) {
			return &client{remote.New("Bazarr", v["url"], true, remote.Header("X-API-KEY", v["api_key"])), v["replace"] != "false"}, nil
		}})
}

type client struct {
	c       *remote.Client
	replace bool
}

func (b *client) Replaces() bool { return b.replace }

func (b *client) Check(ctx context.Context) adapter.Health {
	var x struct {
		Data struct {
			Version string `json:"bazarr_version"`
			Sonarr  string `json:"sonarr_version"`
			Radarr  string `json:"radarr_version"`
		} `json:"data"`
	}
	status, err := b.c.JSON(ctx, "GET", "/api/system/status", nil, &x)
	if h, bad := b.c.Problem(status, err); bad {
		return h
	}
	if status != 200 || x.Data.Version == "" {
		return remote.Failed("That address doesn't answer like Bazarr.", "Check the address. If Bazarr uses a base URL, include it.")
	}
	reads := func(v, ours string) string {
		if v == ours {
			return "Connected"
		}
		return "Not connected"
	}
	movies, shows := reads(x.Data.Radarr, arr.Radarr), reads(x.Data.Sonarr, arr.Sonarr)
	h := adapter.Health{State: adapter.OK, Message: "Connected", Details: []adapter.Detail{{Label: "Version", Value: x.Data.Version}, {Label: "Movies", Value: movies}, {Label: "TV shows", Value: shows}}}
	if movies == shows && movies != "Connected" {
		h.State, h.Message, h.Fix = adapter.Warning, "Bazarr is running, but it doesn't read Cachearr's library yet.", "Follow the steps on the Subtitles page. If you just did, check again in a minute."
	}
	return h
}
