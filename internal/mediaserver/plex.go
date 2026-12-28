package mediaserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

func registerPlex(r *adapter.Registry) {
	r.Register(adapter.Definition{Kind: adapter.MediaServer, Type: "plex", Name: "Plex", Description: "Shows new titles in Plex as soon as they're ready.",
		Fields: []adapter.Field{
			{Key: "url", Label: "Address", Type: adapter.URL, Required: true, Default: "http://plex:32400"},
			{Key: "token", Label: "Token", Type: adapter.Secret, Required: true, Help: "The token of the account that owns this Plex server.", Link: "https://support.plex.tv/articles/204059436-finding-an-authentication-token-x-plex-token/"},
		},
		New: func(v adapter.Values) (adapter.Service, error) {
			token := v["token"]
			return &plex{remote.New("Plex", v["url"], true, func(r *http.Request) {
				r.Header.Set("X-Plex-Token", token)
				r.Header.Set("Accept", "application/json") // it answers in XML otherwise
			})}, nil
		}})
}

type plex struct{ c *remote.Client }

type section struct {
	Key      string `json:"key"`
	Type     string `json:"type"`
	Location []struct {
		Path string `json:"path"`
	} `json:"Location"`
}

func (p *plex) sections(ctx context.Context) ([]section, int, error) {
	var r struct {
		C *struct {
			List []section `json:"Directory"`
		} `json:"MediaContainer"`
	}
	status, err := p.c.JSON(ctx, "GET", "/library/sections", nil, &r)
	if err == nil && status == 200 && r.C == nil {
		return nil, status, remote.ErrNotJSON
	}
	if r.C == nil {
		return nil, status, err
	}
	return r.C.List, status, err
}

func (p *plex) Check(ctx context.Context) adapter.Health {
	list, status, err := p.sections(ctx)
	if status == 401 || status == 403 {
		return remote.Failed("Plex didn't accept the token.", "Use the token of the account that owns this Plex server.")
	}
	if h, bad := p.c.Problem(status, err); bad {
		return h
	}
	if status != 200 {
		return remote.Failed("That address doesn't answer like Plex.", "Check the address. Plex usually uses port 32400.")
	}
	h := adapter.Health{State: adapter.OK, Message: "Connected", Details: []adapter.Detail{{Label: "Libraries", Value: fmt.Sprint(len(list))}}}
	// With this on, a scan while a mount is away makes Plex drop titles and add them again as new.
	// Watch history survives that, since Plex keeps it by title.
	var prefs struct {
		C struct {
			Setting []struct {
				ID    string          `json:"id"`
				Value json.RawMessage `json:"value"`
			} `json:"Setting"`
		} `json:"MediaContainer"`
	}
	if status, err := p.c.JSON(ctx, "GET", "/:/prefs", nil, &prefs); err == nil && status == 200 {
		for _, s := range prefs.C.Setting {
			if on := strings.Trim(string(s.Value), `"`); s.ID == "autoEmptyTrash" && (on == "true" || on == "1") {
				h.State, h.Message = adapter.Warning, "Connected, but Plex empties its trash after every scan."
				h.Fix = "In Plex's settings, open Library and turn off \"Empty trash automatically after every scan\". Otherwise, if a scan runs while your mount is offline, Plex can drop titles and add them again later as new, without your collections and custom posters."
			}
		}
	}
	return h
}

func (p *plex) Refresh(ctx context.Context, folder string) error {
	list, status, err := p.sections(ctx)
	if err := p.c.Need(status, err); err != nil {
		return err
	}
	folder = filepath.Clean(folder)
	for _, s := range list {
		for _, l := range s.Location {
			if Under(folder, l.Path) {
				res, _, err := p.c.Raw(ctx, "GET", "/library/sections/"+url.PathEscape(s.Key)+"/refresh?path="+url.QueryEscape(Present(folder, l.Path)), nil, 1<<20)
				status := 0
				if res != nil {
					status = res.StatusCode
				}
				return p.c.Need(status, err)
			}
		}
	}
	return Uncovered("Plex", folder)
}

func (p *plex) Playing(ctx context.Context) ([]adapter.Playing, error) {
	var r struct {
		C *struct {
			List []struct {
				Type    string `json:"type"`
				Title   string `json:"title"`
				Series  string `json:"grandparentTitle"`
				Season  int    `json:"parentIndex"`
				Episode int    `json:"index"`
				Guid    []struct {
					ID string `json:"id"`
				} `json:"Guid"`
				Media []struct {
					Part []struct {
						File string `json:"file"`
					} `json:"Part"`
				} `json:"Media"`
			} `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := p.c.Need(p.c.JSON(ctx, "GET", "/status/sessions", nil, &r)); err != nil {
		return nil, err
	}
	if r.C == nil {
		return nil, &remote.Outage{Message: "Plex sent a reply Cachearr doesn't understand."}
	}
	out := []adapter.Playing{}
	for _, x := range r.C.List {
		switch x.Type {
		case "episode":
			out = append(out, adapter.Playing{Episode: true, Title: x.Series, Season: x.Season, Number: x.Episode})
		case "movie":
			w := adapter.Playing{Title: x.Title}
			for _, g := range x.Guid {
				if n, ok := strings.CutPrefix(g.ID, "tmdb://"); ok {
					w.TMDB, _ = strconv.Atoi(n)
				}
			}
			for _, m := range x.Media {
				for _, f := range m.Part {
					if n := fromPath(f.File); n > 0 {
						w.TMDB = n
					}
				}
			}
			out = append(out, w)
		}
	}
	return out, nil
}
