package mediaserver

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

// Stay says whose progress stays where it is, in plain words.
func Stay(can string, names []string) string {
	if len(names) == 0 {
		return ""
	}
	who := names[0]
	switch n := len(names); {
	case n > 4:
		who = strings.Join(names[:3], ", ") + fmt.Sprintf(" and %d others", n-3)
	case n > 1:
		who = strings.Join(names[:n-1], ", ") + " and " + names[n-1]
	}
	return can + " It can't be moved for " + who + "."
}

// Emby and Jellyfin let an API key read and set everyone's progress.

const tick = 10_000 // in a millisecond

func (e *emby) Others(context.Context) (string, error) { return "", nil }

// Renew does nothing: a file with another name is a new one to these, so they look it up anyway.
func (e *emby) Renew(context.Context, string, *adapter.Show) error { return nil }

type embyData struct {
	Played   bool   `json:"Played"`
	Position int64  `json:"PlaybackPositionTicks"`
	Count    int    `json:"PlayCount"`
	At       string `json:"LastPlayedDate,omitempty"`
	Favorite bool   `json:"IsFavorite"`
}

func (e *emby) items(ctx context.Context, user string, q url.Values, out any) error {
	path := "/Users/" + url.PathEscape(user) + "/Items?"
	if user == "" {
		path = "/Items?"
	} else if e.jellyfin {
		path = "/Items?userId=" + url.QueryEscape(user) + "&"
	}
	return e.c.Need(e.c.JSON(ctx, "GET", path+q.Encode(), nil, out))
}

func (e *emby) Viewed(ctx context.Context, folder string, _ *adapter.Show) ([]adapter.Viewed, error) {
	var series struct {
		Items []struct {
			ID   string `json:"Id"`
			Path string `json:"Path"`
		} `json:"Items"`
	}
	if err := e.items(ctx, "", url.Values{"Recursive": {"true"}, "IncludeItemTypes": {"Series"}, "Fields": {"Path"}}, &series); err != nil {
		return nil, err
	}
	var users []struct {
		ID   string `json:"Id"`
		Name string `json:"Name"`
	}
	if err := e.c.Need(e.c.JSON(ctx, "GET", "/Users", nil, &users)); err != nil {
		return nil, err
	}
	var out []adapter.Viewed
	for _, x := range series.Items {
		if x.Path == "" || filepath.Clean(x.Path) != filepath.Clean(folder) {
			continue
		}
		for _, u := range users {
			var r struct {
				Items []struct {
					ID    string   `json:"Id"`
					Path  string   `json:"Path"`
					Ticks int64    `json:"RunTimeTicks"`
					Data  embyData `json:"UserData"`
				} `json:"Items"`
			}
			q := url.Values{"ParentId": {x.ID}, "Recursive": {"true"}, "IncludeItemTypes": {"Episode"}, "Fields": {"Path"}, "EnableUserData": {"true"}}
			if err := e.items(ctx, u.ID, q, &r); err != nil {
				return nil, err
			}
			for _, i := range r.Items {
				if i.Path == "" || !Under(filepath.Clean(i.Path), folder) {
					continue
				}
				out = append(out, adapter.Viewed{User: u.ID, Name: u.Name, Item: i.ID, Path: i.Path, Watched: i.Data.Played, Count: i.Data.Count,
					Position: i.Data.Position / tick, Length: i.Ticks / tick, At: i.Data.At, Favorite: i.Data.Favorite})
			}
		}
	}
	return out, nil
}

func (e *emby) SetViewed(ctx context.Context, now, want adapter.Viewed) error {
	path := "/Users/" + url.PathEscape(now.User) + "/Items/" + url.PathEscape(now.Item) + "/UserData"
	if e.jellyfin {
		path = "/UserItems/" + url.PathEscape(now.Item) + "/UserData?userId=" + url.QueryEscape(now.User)
	}
	if want.Favorite != now.Favorite { // Emby leaves this out of the rest
		how := "POST"
		if !want.Favorite {
			how = "DELETE"
		}
		fav := "/Users/" + url.PathEscape(now.User) + "/FavoriteItems/" + url.PathEscape(now.Item)
		if e.jellyfin {
			fav = "/UserFavoriteItems/" + url.PathEscape(now.Item) + "?userId=" + url.QueryEscape(now.User)
		}
		if err := e.c.Need(e.c.JSON(ctx, how, fav, nil, nil)); err != nil {
			return err
		}
	}
	return e.c.Need(e.c.JSON(ctx, "POST", path, embyData{want.Watched, want.Position * tick, want.Count, want.At, want.Favorite}, nil))
}

// Plex tells and takes only the progress of whoever the token belongs to.

const plexOwner = "owner"

func (p *plex) Others(ctx context.Context) (string, error) {
	var r struct {
		C struct {
			List []struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			} `json:"Account"`
		} `json:"MediaContainer"`
	}
	if err := p.c.Need(p.c.JSON(ctx, "GET", "/accounts", nil, &r)); err != nil {
		return "", err
	}
	var names []string
	for _, a := range r.C.List {
		if a.ID > 1 && a.Name != "" { // 1 is the owner
			names = append(names, a.Name)
		}
	}
	return Stay("Plex lets Cachearr move only the server owner's progress.", names), nil
}

type plexItem struct {
	Key   string `json:"ratingKey"`
	Title string `json:"title"`
	Year  int    `json:"year"`
	Own   any    `json:"guid"` // Plex sends both, and without this one Go would read it as the list below
	Guid  []struct {
		ID string `json:"id"`
	} `json:"Guid"`
	Views  int   `json:"viewCount"`
	Offset int64 `json:"viewOffset"`
	Length int64 `json:"duration"`
	At     int64 `json:"lastViewedAt"`
	Media  []struct {
		Part []struct {
			File string `json:"file"`
		} `json:"Part"`
	} `json:"Media"`
}

func (p *plex) list(ctx context.Context, path string) ([]plexItem, error) {
	var r struct {
		C *struct {
			List []plexItem `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := p.c.Need(p.c.JSON(ctx, "GET", path, nil, &r)); err != nil {
		return nil, err
	}
	if r.C == nil {
		return nil, &remote.Outage{Message: "Plex sent a reply Cachearr doesn't understand."}
	}
	return r.C.List, nil
}

func (x plexItem) is(show *adapter.Show) bool {
	for _, g := range x.Guid {
		if g.ID == "tmdb://"+strconv.Itoa(show.TMDB) || show.TVDB > 0 && g.ID == "tvdb://"+strconv.Itoa(show.TVDB) || show.IMDB != "" && g.ID == "imdb://"+show.IMDB {
			return true
		}
	}
	return strings.EqualFold(x.Title, show.Title) && (x.Year == 0 || show.Year == 0 || x.Year == show.Year)
}

// in lists a show's episodes in a folder, by the show's own key.
func (p *plex) in(ctx context.Context, folder string, show *adapter.Show) (map[string][]plexItem, error) {
	libs, status, err := p.sections(ctx)
	if err := p.c.Need(status, err); err != nil {
		return nil, err
	}
	out := map[string][]plexItem{}
	for _, s := range libs {
		for _, l := range s.Location {
			if !Under(folder, l.Path) {
				continue
			}
			shows, err := p.list(ctx, "/library/sections/"+url.PathEscape(s.Key)+"/all?type=2&includeGuids=1")
			if err != nil {
				return nil, err
			}
			for _, x := range shows {
				if !x.is(show) {
					continue
				}
				eps, err := p.list(ctx, "/library/metadata/"+url.PathEscape(x.Key)+"/allLeaves")
				if err != nil {
					return nil, err
				}
				out[x.Key] = eps
			}
			break
		}
	}
	return out, nil
}

func (p *plex) Viewed(ctx context.Context, folder string, show *adapter.Show) ([]adapter.Viewed, error) {
	list, err := p.in(ctx, folder, show)
	if err != nil {
		return nil, err
	}
	var out []adapter.Viewed
	for _, eps := range list {
		for _, x := range eps {
			for _, m := range x.Media {
				if len(m.Part) == 0 || !Under(filepath.Clean(m.Part[0].File), folder) {
					continue
				}
				v := adapter.Viewed{User: plexOwner, Name: "The owner", Item: x.Key, Path: m.Part[0].File, Watched: x.Views > 0, Count: x.Views, Position: x.Offset, Length: x.Length}
				if x.At > 0 {
					v.At = strconv.FormatInt(x.At, 10)
				}
				out = append(out, v)
			}
		}
	}
	return out, nil
}

func (p *plex) SetViewed(ctx context.Context, now, want adapter.Viewed) error {
	do := func(what string, q url.Values) error {
		q.Set("identifier", "com.plexapp.plugins.library")
		q.Set("key", now.Item)
		res, _, err := p.c.Raw(ctx, "GET", "/:/"+what+"?"+q.Encode(), nil, 1<<20)
		status := 0
		if res != nil {
			status = res.StatusCode
		}
		return p.c.Need(status, err)
	}
	how := "unscrobble"
	if want.Watched {
		how = "scrobble"
	}
	if now.Watched != want.Watched || now.Position > 0 { // both also clear the position
		if err := do(how, url.Values{}); err != nil {
			return err
		}
	}
	if want.Position > 0 {
		return do("progress", url.Values{"state": {"stopped"}, "time": {strconv.FormatInt(want.Position, 10)}})
	}
	return nil
}

// Renew makes Plex look a show up again. It keeps the titles of the old numbers otherwise.
func (p *plex) Renew(ctx context.Context, folder string, show *adapter.Show) error {
	list, err := p.in(ctx, folder, show)
	if err != nil {
		return err
	}
	for key := range list {
		if e := p.c.Need(p.c.JSON(ctx, "PUT", "/library/metadata/"+url.PathEscape(key)+"/refresh?force=1", nil, nil)); e != nil {
			err = cmp.Or(err, e)
		}
	}
	return err
}
