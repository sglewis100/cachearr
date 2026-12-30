package mediaserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

// again is how far back a list of plays is read once more, for those a server noted late.
const again = 48 * time.Hour

func number(s string) int { n, _ := strconv.Atoi(s); return n }

func stamp(s string) int64 {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || t.Year() < 1971 {
		return 0
	}
	return t.Unix()
}

func back(next string) int64 {
	n, _ := strconv.ParseInt(next, 10, 64)
	if n == 0 {
		return 0
	}
	return n - int64(again.Seconds())
}

// Emby and Jellyfin remember how far someone is with each item, and note every start and stop in their
// activity log. A mark that changed without such a note was set by hand.

func (e *emby) Viewers(ctx context.Context) ([]adapter.Viewer, error) {
	var users []struct {
		ID   string `json:"Id"`
		Name string `json:"Name"`
	}
	if err := e.c.Need(e.c.JSON(ctx, "GET", "/Users", nil, &users)); err != nil {
		return nil, err
	}
	out := []adapter.Viewer{}
	for _, u := range users {
		out = append(out, adapter.Viewer{ID: u.ID, Name: u.Name})
	}
	return out, nil
}

type embyItem struct {
	ID       string            `json:"Id"`
	Type     string            `json:"Type"`
	Name     string            `json:"Name"`
	Path     string            `json:"Path"`
	Year     int               `json:"ProductionYear"`
	Series   string            `json:"SeriesName"`
	SeriesID string            `json:"SeriesId"`
	Season   int               `json:"ParentIndexNumber"`
	Episode  int               `json:"IndexNumber"`
	Ticks    int64             `json:"RunTimeTicks"`
	IDs      map[string]string `json:"ProviderIds"`
	Data     embyData          `json:"UserData"`
}

func (x *embyItem) id(site string) string {
	for k, v := range x.IDs {
		if strings.EqualFold(k, site) {
			return v
		}
	}
	return ""
}

func (x *embyItem) tmdb() int {
	if n := fromPath(x.Path); n > 0 {
		return n
	}
	return number(x.id("tmdb"))
}

type embyPage struct {
	Items []embyItem `json:"Items"`
	Total int        `json:"TotalRecordCount"`
}

const (
	embyFields = "Path,ProviderIds,ProductionYear,UserDataLastPlayedDate,UserDataPlayCount"
	embySome   = 200 // items asked for at once
)

func (e *emby) seen(ctx context.Context, user, filter string, start, limit int) (*embyPage, error) {
	r := &embyPage{}
	q := url.Values{"Recursive": {"true"}, "IncludeItemTypes": {"Movie,Episode"}, "Filters": {filter}, "Fields": {embyFields}, "EnableImages": {"false"}, "EnableUserData": {"true"},
		"SortBy": {"SortName"}, "StartIndex": {strconv.Itoa(start)}, "Limit": {strconv.Itoa(limit)}}
	return r, e.items(ctx, user, q, r)
}

func (e *emby) allSeen(ctx context.Context, user, filter string) (out []embyItem, _ error) {
	for {
		r, err := e.seen(ctx, user, filter, len(out), 1000)
		if err != nil {
			return nil, err
		}
		out = append(out, r.Items...)
		if len(r.Items) == 0 || len(out) >= r.Total {
			return out, nil
		}
	}
}

func (e *emby) byID(ctx context.Context, user string, ids []string) (out []embyItem, _ error) {
	for some := range slices.Chunk(ids, embySome) {
		var r embyPage
		if err := e.items(ctx, user, url.Values{"Ids": {strings.Join(some, ",")}, "Fields": {embyFields}, "EnableUserData": {"true"}}, &r); err != nil {
			return nil, err
		}
		out = append(out, r.Items...)
	}
	return out, nil
}

// log lists what one person played, the oldest first, and says how far back it goes. Next is the latest entry's
// time, whoever it's about.
func (e *emby) log(ctx context.Context, user string, since int64) (plays []adapter.Play, from, next int64, _ error) {
	type note struct {
		ID   any    `json:"Id"`
		Type string `json:"Type"`
		Item string `json:"ItemId"`
		Date string `json:"Date"`
		User string `json:"UserId"`
	}
	var notes []note
	for total := 0; ; {
		var r struct {
			Items []json.RawMessage `json:"Items"`
			Total int               `json:"TotalRecordCount"`
		}
		q := url.Values{"StartIndex": {strconv.Itoa(total)}, "Limit": {"1000"}}
		if since > 0 {
			q.Set("MinDate", time.Unix(since, 0).UTC().Format(time.RFC3339))
		}
		if err := e.c.Need(e.c.JSON(ctx, "GET", "/System/ActivityLog/Entries?"+q.Encode(), nil, &r)); err != nil {
			return nil, 0, 0, err
		}
		for _, raw := range r.Items {
			var n note
			if json.Unmarshal(raw, &n) == nil {
				notes = append(notes, n)
			}
		}
		if total += len(r.Items); len(r.Items) == 0 || total >= r.Total || total >= 20_000 {
			break
		}
	}
	names := map[string]bool{} // whether a user the log names is this one
	mine := func(id string) (bool, error) {
		if strings.EqualFold(strings.ReplaceAll(id, "-", ""), strings.ReplaceAll(user, "-", "")) {
			return true, nil
		}
		if is, ok := names[id]; ok || e.jellyfin {
			return is, nil
		}
		// Emby's log has short numbers of its own for people.
		var u struct {
			ID string `json:"Id"`
		}
		status, err := e.c.JSON(ctx, "GET", "/Users/"+url.PathEscape(id), nil, &u)
		if status != 404 {
			if err := e.c.Need(status, err); err != nil {
				return false, err
			}
		}
		names[id] = u.ID == user
		return names[id], nil
	}
	began, known := map[string]int{}, map[string]bool{} // where in plays an item was started, and what's in there
	from = time.Now().Unix()
	for _, n := range slices.Backward(notes) {
		at := stamp(n.Date)
		if at == 0 {
			continue
		}
		from, next = min(from, at), max(next, at)
		kind := strings.ToLower(n.Type)
		start, stop := kind == "playback.start" || kind == "videoplayback", kind == "playback.stop" || kind == "videoplaybackstopped"
		if !start && !stop || n.Item == "" {
			continue
		}
		if is, err := mine(n.User); err != nil {
			return nil, 0, 0, err
		} else if !is {
			continue
		}
		// A start and its stop are one play, known by the start.
		if i, ok := began[n.Item]; ok && stop {
			plays[i].At = at
			delete(began, n.Item)
			continue
		}
		if stop && known[n.Item] {
			continue // told twice
		}
		known[n.Item] = true
		p := adapter.Play{Key: fmt.Sprintf("log %v", n.ID), Item: n.Item, At: at, Seconds: -1, Open: true}
		if start {
			p.From, began[n.Item] = at, len(plays)
		}
		plays = append(plays, p)
	}
	return plays, from, next, nil
}

func (e *emby) Viewings(ctx context.Context, viewer, next string, known int) (*adapter.Viewings, error) {
	// The marks are read first. What's finished while this goes on is then in the log, and in the marks next time.
	played, err := e.seen(ctx, viewer, "IsPlayed", 0, 1)
	if err != nil {
		return nil, err
	}
	out := &adapter.Viewings{All: next == "" || played.Total != known, Next: next}
	list, err := e.allSeen(ctx, viewer, "IsResumable")
	if err != nil {
		return nil, err
	}
	if out.All {
		more, err := e.allSeen(ctx, viewer, "IsPlayed")
		if err != nil {
			return nil, err
		}
		list = append(list, more...)
	}
	last := int64(0)
	if out.Plays, out.Since, last, err = e.log(ctx, viewer, back(next)); err != nil {
		return nil, err
	}
	if last > 0 {
		out.Next = strconv.FormatInt(last, 10)
	} else if next == "" {
		out.Next = strconv.FormatInt(time.Now().Unix(), 10)
	}
	have := map[string]bool{}
	list = slices.DeleteFunc(list, func(x embyItem) bool { was := have[x.ID]; have[x.ID] = true; return was })
	var more []string
	for _, p := range out.Plays {
		if !have[p.Item] {
			have[p.Item] = true
			more = append(more, p.Item)
		}
	}
	extra, err := e.byID(ctx, viewer, more)
	if err != nil {
		return nil, err
	}
	list = append(list, extra...)
	shows, ids := map[string]*embyItem{}, []string{}
	for _, x := range list {
		if x.Type == "Episode" && x.SeriesID != "" && shows[x.SeriesID] == nil {
			shows[x.SeriesID] = &embyItem{}
			ids = append(ids, x.SeriesID)
		}
	}
	series, err := e.byID(ctx, "", ids)
	if err != nil {
		return nil, err
	}
	for _, x := range series {
		shows[x.ID] = &x
	}
	for _, x := range list {
		w := adapter.Watched{Title: x.Name, Year: x.Year, Length: x.Ticks / tick / 1000, TMDB: x.tmdb(), IMDB: x.id("imdb")}
		switch x.Type {
		case "Movie":
		case "Episode":
			s := cmpItem(shows[x.SeriesID])
			w = adapter.Watched{Episode: true, Title: x.Series, Year: s.Year, Season: x.Season, Number: x.Episode, Name: x.Name, Length: w.Length, TMDB: s.tmdb(), TVDB: number(s.id("tvdb")), IMDB: s.id("imdb")}
			if n := fromPath(x.Path); n > 0 {
				w.TMDB = n
			}
		default:
			continue
		}
		out.Marks = append(out.Marks, adapter.Mark{Item: x.ID, What: w, Watched: x.Data.Played, Count: x.Data.Count, Position: x.Data.Position / tick / 1000, At: stamp(x.Data.At)})
	}
	return out, nil
}

func cmpItem(x *embyItem) *embyItem {
	if x == nil {
		return &embyItem{}
	}
	return x
}

// Plex keeps a history of what everyone finished. How far someone is, and marks set by hand, it only tells
// about the owner.

const plexOwnerID = "1"

func (p *plex) Viewers(ctx context.Context) ([]adapter.Viewer, error) {
	var r struct {
		C struct {
			List []struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"Account"`
		} `json:"MediaContainer"`
	}
	if err := p.c.Need(p.c.JSON(ctx, "GET", "/accounts", nil, &r)); err != nil {
		return nil, err
	}
	out := []adapter.Viewer{}
	for _, a := range r.C.List {
		v := adapter.Viewer{ID: strconv.FormatInt(a.ID, 10), Name: a.Name}
		if v.ID == plexOwnerID {
			v.Detail = "The owner"
		}
		if v.Name != "" { // those without one never used the server
			out = append(out, v)
		}
	}
	return out, nil
}

type plexPlay struct {
	plexItem
	Type    string `json:"type"`
	Series  string `json:"grandparentTitle"`
	Show    string `json:"grandparentRatingKey"`
	ShowKey string `json:"grandparentKey"`
	Season  int    `json:"parentIndex"`
	Episode int    `json:"index"`
	Account int64  `json:"accountID"`
	Play    string `json:"historyKey"`
	Seen    int64  `json:"viewedAt"`
}

func (p *plex) plays(ctx context.Context, path string) (list []plexPlay, total int, _ error) {
	var r struct {
		C *struct {
			Total int        `json:"totalSize"`
			List  []plexPlay `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	status, err := p.c.JSON(ctx, "GET", path, nil, &r)
	if status == 404 && err == nil {
		return nil, 0, nil // everything that was asked for is gone
	}
	if err := p.c.Need(status, err); err != nil {
		return nil, 0, err
	}
	if r.C == nil {
		return nil, 0, &remote.Outage{Message: "Plex sent a reply Cachearr doesn't understand."}
	}
	return r.C.List, r.C.Total, nil
}

func plexPage(start, size int) string {
	return fmt.Sprintf("&X-Plex-Container-Start=%d&X-Plex-Container-Size=%d", start, size)
}

func (p *plex) allPlays(ctx context.Context, path string) (out []plexPlay, _ error) {
	for {
		list, total, err := p.plays(ctx, path+plexPage(len(out), 500))
		if err != nil {
			return nil, err
		}
		out = append(out, list...)
		if len(list) == 0 || len(out) >= total {
			return out, nil
		}
	}
}

func (p *plex) details(ctx context.Context, into map[string]plexPlay, keys []string) error {
	keys = slices.DeleteFunc(slices.Compact(slices.Sorted(slices.Values(keys))), func(k string) bool { _, ok := into[k]; return ok || k == "" })
	for some := range slices.Chunk(keys, 100) {
		list, _, err := p.plays(ctx, "/library/metadata/"+strings.Join(some, ",")+"?includeGuids=1")
		if err != nil {
			return err
		}
		for _, x := range list {
			into[x.Key] = x
		}
	}
	return nil
}

func (x *plexItem) sites() (tmdb, tvdb int, imdb string) {
	for _, g := range x.Guid {
		site, id, _ := strings.Cut(g.ID, "://")
		switch site {
		case "tmdb":
			tmdb = number(id)
		case "tvdb":
			tvdb = number(id)
		case "imdb":
			imdb = id
		}
	}
	return tmdb, tvdb, imdb
}

func (x *plexItem) numbered() int {
	for _, m := range x.Media {
		for _, f := range m.Part {
			if n := fromPath(f.File); n > 0 {
				return n
			}
		}
	}
	return 0
}

func (x *plexPlay) show() string {
	if x.Show != "" {
		return x.Show
	}
	return x.ShowKey[strings.LastIndex(x.ShowKey, "/")+1:]
}

func (p *plex) Viewings(ctx context.Context, viewer, next string, known int) (*adapter.Viewings, error) {
	out := &adapter.Viewings{Next: next}
	var marks []plexPlay
	if viewer == plexOwnerID {
		libs, status, err := p.sections(ctx)
		if err := p.c.Need(status, err); err != nil {
			return nil, err
		}
		total, lists := 0, []string{}
		for _, s := range libs {
			kind := map[string]string{"movie": "1", "show": "4"}[s.Type]
			if kind == "" {
				continue
			}
			path := "/library/sections/" + url.PathEscape(s.Key) + "/all?includeGuids=1&type=" + kind
			lists = append(lists, path)
			_, n, err := p.plays(ctx, path+"&viewCount%3E=1"+plexPage(0, 0))
			if err != nil {
				return nil, err
			}
			total += n
		}
		out.All = next == "" || total != known
		for _, path := range lists {
			ways := []string{"&viewOffset%3E=1"}
			if out.All {
				ways = append(ways, "&viewCount%3E=1")
			}
			for _, w := range ways {
				list, err := p.allPlays(ctx, path+w)
				if err != nil {
					return nil, err
				}
				marks = append(marks, list...)
			}
		}
	}
	since, last := back(next), int64(0)
	var plays []plexPlay
	for start := 0; ; {
		list, total, err := p.plays(ctx, "/status/sessions/history/all?sort=viewedAt:desc&accountID="+url.QueryEscape(viewer)+plexPage(start, 500))
		if err != nil {
			return nil, err
		}
		for _, x := range list {
			last = max(last, x.Seen)
			if strconv.FormatInt(x.Account, 10) == viewer && x.Seen >= since && x.Seen > 0 {
				plays = append(plays, x)
			}
		}
		if start += len(list); len(list) == 0 || start >= total || list[len(list)-1].Seen < since {
			break
		}
	}
	if last > 0 {
		out.Next = strconv.FormatInt(last, 10)
	} else if next == "" {
		out.Next = strconv.FormatInt(time.Now().Unix(), 10)
	}
	items, keys := map[string]plexPlay{}, []string{}
	for _, x := range plays {
		keys = append(keys, x.Key)
	}
	if err := p.details(ctx, items, keys); err != nil {
		return nil, err
	}
	keys = nil
	for _, x := range append(slices.Clone(marks), plays...) {
		if x.Type == "episode" {
			keys = append(keys, x.show())
		}
	}
	if err := p.details(ctx, items, keys); err != nil {
		return nil, err
	}
	what := func(x, full plexPlay) (adapter.Watched, bool) {
		w := adapter.Watched{Title: x.Title, Year: max(x.Year, full.Year), Length: max(x.Length, full.Length) / 1000}
		ids := full
		switch x.Type {
		case "movie":
		case "episode":
			ids = items[x.show()]
			w = adapter.Watched{Episode: true, Title: x.Series, Year: ids.Year, Season: x.Season, Number: x.Episode, Name: x.Title, Length: w.Length}
		default:
			return w, false
		}
		w.TMDB, w.TVDB, w.IMDB = ids.sites()
		if n := max(x.numbered(), full.numbered()); n > 0 {
			w.TMDB = n
		}
		return w, true
	}
	have := map[string]bool{}
	for _, x := range marks {
		if w, ok := what(x, x); ok && !have[x.Key] {
			have[x.Key] = true
			out.Marks = append(out.Marks, adapter.Mark{Item: x.Key, What: w, Watched: x.Views > 0, Count: x.Views, Position: x.Offset / 1000, At: x.At})
		}
	}
	for _, x := range slices.Backward(plays) {
		if w, ok := what(x, items[x.Key]); ok {
			out.Plays = append(out.Plays, adapter.Play{Key: x.Play, Item: x.Key, What: w, At: x.Seen, Position: w.Length, Seconds: -1, Finished: true})
		}
	}
	return out, nil
}
