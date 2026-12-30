package mediaserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

// Emby and Jellyfin share a past, so most of their API is still the same.
type emby struct {
	c        *remote.Client
	jellyfin bool
}

func registerEmby(r *adapter.Registry) {
	r.Register(adapter.Definition{Kind: adapter.MediaServer, Type: "emby", Name: "Emby", Description: "Shows new titles in Emby as soon as they're ready.",
		Fields: []adapter.Field{
			{Key: "url", Label: "Address", Type: adapter.URL, Required: true, Default: "http://emby:8096"},
			{Key: "api_key", Label: "API key", Type: adapter.Secret, Required: true, Help: "In Emby's settings, open API Keys under Advanced and create one."},
		},
		New: func(v adapter.Values) (adapter.Service, error) {
			key := v["api_key"]
			return &emby{c: remote.New("Emby", v["url"], true, func(r *http.Request) { r.Header.Set("X-Emby-Token", key) })}, nil
		}})
}

func registerJellyfin(r *adapter.Registry) {
	r.Register(adapter.Definition{Kind: adapter.MediaServer, Type: "jellyfin", Name: "Jellyfin", Description: "Shows new titles in Jellyfin as soon as they're ready.",
		Fields: []adapter.Field{
			{Key: "url", Label: "Address", Type: adapter.URL, Required: true, Default: "http://jellyfin:8096"},
			{Key: "api_key", Label: "API key", Type: adapter.Secret, Required: true, Help: "In Jellyfin's dashboard, open API Keys and create one."},
		},
		New: func(v adapter.Values) (adapter.Service, error) {
			key := strings.NewReplacer(`"`, "", `\`, "").Replace(v["api_key"])
			return &emby{remote.New("Jellyfin", v["url"], true, func(r *http.Request) { r.Header.Set("Authorization", `MediaBrowser Token="`+key+`"`) }), true}, nil
		}})
}

type virtual struct {
	Name      string         `json:"Name"`
	Locations []string       `json:"Locations"`
	ItemID    string         `json:"ItemId"`
	Options   map[string]any `json:"LibraryOptions"`
}

type embyWork struct{ option, name string }

// Emby keeps preview thumbnails and chapter images in one setting. Jellyfin has one for each.
var (
	embyRisky = []embyWork{{"EnableChapterImageExtraction", "Generate video preview thumbnails"},
		{"EnableMarkerDetection", "Generate intro video markers"}, {"EnableCreditsDetection", "Generate credits video markers"}}
	jellyfinRisky = []embyWork{{"EnableTrickplayImageExtraction", "Enable trickplay image extraction"}, {"EnableChapterImageExtraction", "Enable chapter image extraction"}}
)

func (e *emby) Inspect(ctx context.Context) ([]string, []adapter.MediaLibrary, error) {
	list, status, err := e.libraries(ctx)
	if err := e.c.Need(status, err); err != nil {
		return nil, nil, err
	}
	risky := embyRisky
	if e.jellyfin {
		risky = jellyfinRisky
	}
	var out []adapter.MediaLibrary
	for _, v := range list {
		l := adapter.MediaLibrary{Name: v.Name, Folders: v.Locations}
		for _, w := range risky {
			if v.Options[w.option] == true {
				l.Risky = append(l.Risky, w.name)
			}
		}
		for _, name := range []string{"Image Capture", "Screen Grabber", "Embedded Image Extractor"} {
			if slices.ContainsFunc(v.kinds(), func(k embyKind) bool { return slices.Contains(k.Pictures, name) }) {
				l.Risky = append(l.Risky, name)
			}
		}
		l.Order = v.order()
		out = append(out, l)
	}
	return nil, out, nil
}

// embyKind is which sites a library asks about its series, seasons or episodes.
type embyKind struct {
	Type     string   `json:"Type"`
	On       []string `json:"MetadataFetchers"`
	Sorted   []string `json:"MetadataFetcherOrder"` // may name some that are off
	Pictures []string `json:"ImageFetchers"`
}

func (v virtual) kinds() (out []embyKind) {
	b, _ := json.Marshal(v.Options["TypeOptions"])
	json.Unmarshal(b, &out)
	return out
}

// order is the first site that's asked about episodes and has an order of its own.
func (v virtual) order() string {
	for _, k := range v.kinds() {
		if k.Type != "Episode" {
			continue
		}
		for _, x := range append(slices.Clone(k.Sorted), k.On...) {
			if by := map[string]string{"themoviedb": adapter.ByTMDB, "thetvdb": adapter.ByTVDB}[strings.ToLower(x)]; by != "" && slices.Contains(k.On, x) {
				return by
			}
		}
	}
	return ""
}

func (e *emby) libraries(ctx context.Context) ([]virtual, int, error) {
	var r []virtual
	status, err := e.c.JSON(ctx, "GET", "/Library/VirtualFolders", nil, &r)
	return r, status, err
}

func (e *emby) Check(ctx context.Context) adapter.Health {
	list, status, err := e.libraries(ctx)
	if status == 401 || status == 403 {
		return e.c.BadKey()
	}
	if h, bad := e.c.Problem(status, err); bad {
		return h
	}
	if status != 200 {
		return remote.Failed("That address doesn't answer like "+e.c.Name+".", "Check the address. If "+e.c.Name+" uses a base URL, include it.")
	}
	return adapter.Health{State: adapter.OK, Message: "Connected", Details: []adapter.Detail{{Label: "Libraries", Value: fmt.Sprint(len(list))}}}
}

func (e *emby) Refresh(ctx context.Context, folder string) error {
	list, status, err := e.libraries(ctx)
	if err := e.c.Need(status, err); err != nil {
		return err
	}
	folder = filepath.Clean(folder)
	for _, l := range list {
		for _, root := range l.Locations {
			if !Under(folder, root) {
				continue
			}
			if e.jellyfin {
				return e.refreshItem(ctx, folder, root, l.ItemID)
			}
			kind := "Modified"
			if Present(folder, root) != folder {
				kind = "Deleted"
			}
			body := map[string]any{"Updates": []map[string]string{{"Path": folder, "UpdateType": kind}}}
			return e.c.Need(e.c.JSON(ctx, "POST", "/Library/Media/Updated", body, nil))
		}
	}
	return Uncovered(e.c.Name, folder)
}

var suffix = regexp.MustCompile(`( \(\d{4}\))?( \{tmdb-\d+\})?$`)

// refreshItem is for Jellyfin, which was seen to ignore notices about changed folders. A title it
// already has is refreshed by itself. For a new or removed one, its library is looked through.
func (e *emby) refreshItem(ctx context.Context, folder, root, library string) error {
	id, how := library, "?metadataRefreshMode=Default&imageRefreshMode=Default"
	if Present(folder, root) == folder {
		var r struct {
			Items []struct {
				ID   string `json:"Id"`
				Path string `json:"Path"`
			} `json:"Items"`
		}
		q := url.Values{"recursive": {"true"}, "includeItemTypes": {"Movie,Series"}, "fields": {"Path"}, "limit": {"200"}, "searchTerm": {suffix.ReplaceAllString(filepath.Base(folder), "")}}
		if err := e.c.Need(e.c.JSON(ctx, "GET", "/Items?"+q.Encode(), nil, &r)); err != nil {
			return err
		}
		for _, x := range r.Items {
			if x.Path != "" && Under(filepath.Clean(x.Path), folder) {
				id, how = x.ID, "?metadataRefreshMode=FullRefresh&imageRefreshMode=Default"
			}
		}
	}
	if id == "" {
		return &remote.Outage{Message: "Jellyfin didn't say which library to refresh."}
	}
	return e.c.Need(e.c.JSON(ctx, "POST", "/Items/"+url.PathEscape(id)+"/Refresh"+how, nil, nil))
}

func (e *emby) Playing(ctx context.Context) ([]adapter.Playing, error) {
	var r []struct {
		ID    string `json:"Id"`
		State struct {
			Position int64 `json:"PositionTicks"`
			Paused   bool  `json:"IsPaused"`
		} `json:"PlayState"`
		Item *struct {
			Type    string            `json:"Type"`
			Name    string            `json:"Name"`
			Series  string            `json:"SeriesName"`
			Season  int               `json:"ParentIndexNumber"`
			Episode int               `json:"IndexNumber"`
			Last    int               `json:"IndexNumberEnd"`
			Path    string            `json:"Path"`
			IDs     map[string]string `json:"ProviderIds"`
		} `json:"NowPlayingItem"`
	}
	if err := e.c.Need(e.c.JSON(ctx, "GET", "/Sessions", nil, &r)); err != nil {
		return nil, err
	}
	out := []adapter.Playing{}
	for _, x := range r {
		switch i := x.Item; {
		case i == nil:
		case i.Type == "Episode":
			for n := i.Episode; n <= max(i.Episode, min(i.Last, i.Episode+20)); n++ {
				out = append(out, adapter.Playing{Episode: true, Title: i.Series, Season: i.Season, Number: n, Session: x.ID, Position: x.State.Position, Paused: x.State.Paused})
			}
		case i.Type == "Movie":
			p := adapter.Playing{Title: i.Name, TMDB: fromPath(i.Path), Session: x.ID, Position: x.State.Position, Paused: x.State.Paused}
			for k, v := range i.IDs {
				if p.TMDB == 0 && strings.EqualFold(k, "tmdb") {
					p.TMDB, _ = strconv.Atoi(v)
				}
			}
			out = append(out, p)
		}
	}
	return out, nil
}
