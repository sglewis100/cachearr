package mediaserver

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cachearr/internal/adapter"
)

// answering replies by the start of the address, the longest first.
func answering(t *testing.T, replies map[string]string) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		at, best := r.URL.RequestURI(), ""
		for k := range replies { // "start of the address|something in it"
			start, part, _ := strings.Cut(k, "|")
			if strings.HasPrefix(at, start) && strings.Contains(at, part) && len(k) > len(best) {
				best = k
			}
		}
		if r.Method != "GET" {
			t.Error("it changed something:", r.Method, at)
		}
		if best == "" {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, replies[best])
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func historian(t *testing.T, typ, url string) adapter.Historian {
	reg := adapter.NewRegistry()
	Register(reg)
	d, _ := reg.Get(typ)
	s, err := d.New(adapter.Values{"url": url, "token": "k", "api_key": "k"})
	if err != nil {
		t.Fatal(err)
	}
	return s.(adapter.Historian)
}

func brief(v *adapter.Viewings) string {
	var out []string
	w := func(x adapter.Watched) string {
		return fmt.Sprintf("%s %d %dx%d of %d", x.Title, x.TMDB, x.Season, x.Number, x.Length)
	}
	for _, p := range v.Plays {
		out = append(out, fmt.Sprintf("play %s: %s at %d open=%v done=%v", p.Key, w(p.What), p.At, p.Open, p.Finished))
	}
	for _, m := range v.Marks {
		out = append(out, fmt.Sprintf("mark %s: %s watched=%v pos=%d at=%d", m.Item, w(m.What), m.Watched, m.Position, m.At))
	}
	return strings.Join(append(out, fmt.Sprint("all=", v.All, " next=", v.Next, " since=", v.Since)), "\n")
}

func TestPlexViewings(t *testing.T) {
	list := func(items string, total int) string {
		return fmt.Sprintf(`{"MediaContainer":{"size":1,"totalSize":%d,"Metadata":[%s]}}`, total, items)
	}
	e3 := `{"ratingKey":"13","type":"episode","title":"Part 3","grandparentTitle":"Stand In","grandparentRatingKey":"10","grandparentKey":"/library/metadata/10","parentIndex":1,"index":3,"duration":2520000`
	show := `{"ratingKey":"10","type":"show","title":"Stand In","year":1987,"Guid":[{"id":"tmdb://7225"},{"id":"tvdb://9"}]}`
	past := func(key, item, who string, at int) string {
		return fmt.Sprintf(`{"historyKey":"/status/sessions/history/%s","ratingKey":"1%s","type":"episode","title":"Part","grandparentTitle":"Stand In","grandparentKey":"/library/metadata/10","parentIndex":1,"index":%s,"viewedAt":%d,"accountID":%s}`, key, item, item, at, who)
	}
	url := answering(t, map[string]string{
		"/accounts":               `{"MediaContainer":{"Account":[{"id":0,"name":""},{"id":1,"name":"owner"},{"id":77,"name":"other"}]}}`,
		"/library/sections":       `{"MediaContainer":{"Directory":[{"key":"2","type":"show","Location":[{"path":"/tv"}]},{"key":"3","type":"artist"}]}}`,
		"/library/sections/2/all": list(e3+`,"viewCount":1,"lastViewedAt":500}`, 1),
		"/library/sections/2/all?includeGuids=1&type=4&viewOffset%3E=1": list(strings.ReplaceAll(strings.ReplaceAll(e3, `"13"`, `"14"`), `"index":3`, `"index":4`)+`,"viewOffset":720000,"lastViewedAt":900}`, 1),
		"/status/sessions/history/all":                                  list(past("9", "5", "1", 800)+","+past("8", "3", "77", 700), 2),
		"/library/metadata/1":                                           list(e3+"}", 1),
		"/library/metadata/10":                                          list(show, 1),
	})
	p := historian(t, "plex", url)
	who, err := p.Viewers(t.Context())
	if err != nil || len(who) != 2 || who[0].Detail != "The owner" || who[1].ID != "77" {
		t.Errorf("%+v %v", who, err)
	}
	v, err := p.Viewings(t.Context(), "1", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := brief(v), `play /status/sessions/history/9: Stand In 7225 1x5 of 0 at 800 open=false done=true
mark 14: Stand In 7225 1x4 of 2520 watched=false pos=720 at=900
mark 13: Stand In 7225 1x3 of 2520 watched=true pos=0 at=500
all=true next=800 since=0`; got != want {
		t.Error(got)
	}
	// Nothing but what they finished is known about anyone else.
	if v, err = p.Viewings(t.Context(), "77", "", 0); err != nil || len(v.Marks) != 0 || len(v.Plays) != 1 || v.All {
		t.Errorf("%+v %v", v, err)
	}
}

func TestJellyfinViewings(t *testing.T) {
	item := func(id string, n int, data string) string {
		return fmt.Sprintf(`{"Id":"%s","Type":"Episode","Name":"Part","Path":"/tv/Stand In (1987) {tmdb-7225}/Season 01/x.mkv","SeriesName":"Stand In","SeriesId":"s","ParentIndexNumber":1,"IndexNumber":%d,"RunTimeTicks":25200000000,"UserData":%s}`, id, n, data)
	}
	log := func(id int, typ, item, who, at string) string {
		return fmt.Sprintf(`{"Id":%d,"Type":"%s","ItemId":"%s","Date":"2026-12-30T%sZ","UserId":"%s"}`, id, typ, item, at, who)
	}
	played := item("b", 2, `{"Played":true,"PlayCount":1,"LastPlayedDate":"2026-12-30T10:00:00Z"}`)
	url := answering(t, map[string]string{
		"/Items?|Filters=IsResumable":  `{"Items":[` + item("a", 1, `{"PlaybackPositionTicks":7200000000}`) + `],"TotalRecordCount":1}`,
		"/Items?|Filters=IsPlayed":     `{"Items":[` + played + `],"TotalRecordCount":1}`,
		"/Items?|Ids=s":                `{"Items":[{"Id":"s","Type":"Series","Name":"Stand In","ProductionYear":1987,"ProviderIds":{"Tvdb":"9"}}],"TotalRecordCount":1}`,
		"/System/ActivityLog/Entries?": `{"Items":[` + strings.Join([]string{log(4, "VideoPlaybackStopped", "b", "u", "10:40:00"), log(3, "VideoPlayback", "b", "u", "10:00:00.5"), log(2, "VideoPlayback", "b", "other", "09:00:00"), log(1, "SessionStarted", "", "u", "08:00:00")}, ",") + `],"TotalRecordCount":4}`,
	})
	v, err := historian(t, "jellyfin", url).Viewings(t.Context(), "u", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v.Plays)
	if len(v.Plays) != 1 || v.Plays[0].Key != "log 3" || v.Plays[0].At-v.Plays[0].From != 2400 || !v.Plays[0].Open {
		t.Error(string(b))
	}
	if len(v.Marks) != 2 || v.Marks[0].Position != 720 || v.Marks[0].Watched || v.Marks[1].What.TMDB != 7225 || v.Marks[1].What.TVDB != 9 || v.Marks[1].What.Year != 1987 || !v.Marks[1].Watched || !v.All {
		t.Error(brief(v))
	}
}
