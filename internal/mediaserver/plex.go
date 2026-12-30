package mediaserver

import (
	"context"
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
	Title    string `json:"title"`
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
	return adapter.Health{State: adapter.OK, Message: "Connected", Details: []adapter.Detail{{Label: "Libraries", Value: fmt.Sprint(len(list))}}}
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

// prefs reads settings by name. Plex gives some values as text, some as numbers and some as true or false.
func (p *plex) prefs(ctx context.Context, path string) (map[string]string, error) {
	var r struct {
		C *struct {
			List []struct {
				ID    string `json:"id"`
				Value any    `json:"value"`
			} `json:"Setting"`
		} `json:"MediaContainer"`
	}
	if err := p.c.Need(p.c.JSON(ctx, "GET", path, nil, &r)); err != nil {
		return nil, err
	}
	if r.C == nil {
		return nil, &remote.Outage{Message: "Plex sent a reply Cachearr doesn't understand."}
	}
	out := map[string]string{}
	for _, s := range r.C.List {
		out[s.ID] = fmt.Sprint(s.Value)
	}
	return out, nil
}

// Some work needs both the server's setting and the library's. The server's says when, or never.
var plexWork = []struct{ server, library, name string }{
	{"GenerateBIFBehavior", "enableBIFGeneration", "Generate video preview thumbnails"},
	{"GenerateIntroMarkerBehavior", "enableIntroMarkerGeneration", "Generate intro video markers"},
	{"GenerateCreditsMarkerBehavior", "enableCreditsMarkerGeneration", "Generate credits video markers"},
	{"GenerateAdMarkerBehavior", "enableAdMarkerGeneration", "Generate ad video markers"},
	{"GenerateVADBehavior", "enableVoiceActivityGeneration", "Generate voice activity data"},
}

func on(v string) bool { return v == "true" || v == "1" }

func (p *plex) Inspect(ctx context.Context) ([]string, []adapter.MediaLibrary, error) {
	list, status, err := p.sections(ctx)
	if status == 401 || status == 403 {
		return nil, nil, &remote.Outage{Message: "Plex didn't accept the token."}
	}
	if err := p.c.Need(status, err); err != nil {
		return nil, nil, err
	}
	server, err := p.prefs(ctx, "/:/prefs")
	if err != nil {
		return nil, nil, err
	}
	var wide []string
	if v := server["GenerateChapterThumbBehavior"]; v != "" && v != "never" {
		wide = append(wide, "Generate chapter thumbnails")
	}
	if on(server["ButlerTaskDeepMediaAnalysis"]) {
		wide = append(wide, "Perform extensive media analysis during maintenance")
	}
	if on(server["autoEmptyTrash"]) {
		wide = append(wide, "Empty trash automatically after every scan")
	}
	var out []adapter.MediaLibrary
	for _, s := range list {
		l := adapter.MediaLibrary{Name: s.Title}
		for _, x := range s.Location {
			l.Folders = append(l.Folders, x.Path)
		}
		own, err := p.prefs(ctx, "/library/sections/"+url.PathEscape(s.Key)+"/prefs")
		if err != nil {
			return nil, nil, err
		}
		l.Order = map[string]string{"tmdbAiring": adapter.ByTMDB, "aired": adapter.ByTVDB}[own["showOrdering"]]
		for _, w := range plexWork {
			if v := server[w.server]; v != "" && v != "never" && on(own[w.library]) {
				l.Risky = append(l.Risky, w.name)
			}
		}
		out = append(out, l)
	}
	return wide, out, nil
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
				Own     any    `json:"guid"` // Plex sends both, and without this one Go would read it as the list below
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
