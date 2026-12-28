package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"cachearr/internal/library"
)

func TestBazarr(t *testing.T) {
	a := newApp(t)
	a.s.Arr.Pause = 10 * time.Millisecond
	admin := a.admin()
	get := func(path, key string) (int, string) {
		t.Helper()
		mark := "?"
		if strings.Contains(path, "?") {
			mark = "&"
		}
		res, err := http.Get(a.srv.URL + path + mark + "apikey=" + key)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	key := admin.want(200, "GET", "/api/bazarr", nil)["key"].(string)
	const status = "/radarr/api/v3/system/status"
	if c, _ := get(status, key); c != 401 {
		t.Error("open before anyone added Bazarr", c)
	}
	id := admin.want(200, "POST", "/api/integrations", o{"type": "bazarr", "values": o{"url": "http://127.0.0.1:1", "api_key": "x"}})["id"].(string)
	if c, x := get(status, key); c != 200 || !strings.Contains(x, `"version":"6.`) {
		t.Error(c, x)
	}
	for _, k := range []string{"", "wrong", strings.ToUpper(key)} {
		for _, p := range []string{status, "/sonarr/api/v3/series/", "/radarr/signalr/messages", "/radarr/api/v3/MediaCover/1/poster.jpg", "/sonarr/nothing"} {
			if c, _ := get(p, k); c != 401 {
				t.Errorf("%s with key %q: %d", p, k, c)
			}
		}
	}
	// Being signed in doesn't replace the key, and the key doesn't open anything else.
	if c, _ := admin.do("GET", status, nil); c != 401 {
		t.Error(c)
	}
	if c, _ := get("/api/movies", key); c != 401 {
		t.Error(c)
	}

	run := func(q string, args ...any) {
		t.Helper()
		if _, err := a.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	movie := func(id, title string, n int) {
		run(`INSERT INTO movies(id,tmdb_id,title,year,data,profile,status,refreshed_at,folder,link,created_at) VALUES(?,?,?,2008,json_object('tmdbId',?,'title',?,'year',2008,'language','en'),'best4k','available',0,'/m/'||?,'/m/'||?||'/a.mkv',5)`, id, n, title, n, title, title, title)
		run(`INSERT INTO copies(movie_id,service_id,service,hash,title,target,size,score,points,added,linked_at) VALUES(?,'s','S','h',?||' 2008 1080p BluRay x265-GRP','/t.mkv',5000000,1,'[]',1,5)`, id, title)
	}
	movie("MA", "First", 1)
	_, x := get("/radarr/api/v3/movie", key)
	var list []struct {
		ID        int
		Title     string
		Path      string
		HasFile   bool
		Images    []struct{ URL string }
		MovieFile struct {
			ID   int
			Path string
		}
	}
	if err := json.Unmarshal([]byte(x), &list); err != nil || len(list) != 1 || list[0].Title != "First" || !list[0].HasFile || list[0].MovieFile.ID < 1 || list[0].MovieFile.Path != "/m/First/a.mkv" || len(list[0].Images) != 2 {
		t.Fatal(x, err)
	}
	if c, _ := get("/radarr/api/v3/movie/999", key); c != 404 {
		t.Error(c)
	}

	ctx, done := context.WithTimeout(t.Context(), 20*time.Second)
	defer done()
	c, _, err := websocket.Dial(ctx, a.srv.URL+"/radarr/signalr/messages?access_token="+key+"&id=cachearr", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	c.Write(ctx, websocket.MessageText, []byte("{\"protocol\":\"json\",\"version\":1}\x1e"))
	next := func() string {
		t.Helper()
		for {
			_, b, err := c.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if s := strings.TrimSuffix(string(b), "\x1e"); s != `{"type":6}` {
				return s
			}
		}
	}
	if s := next(); s != "{}" {
		t.Fatal(s)
	}
	movie("MB", "Second", 2)
	a.s.Hub.Publish(library.Topic)
	if s := next(); !strings.Contains(s, `"target":"receiveMessage"`) || !strings.Contains(s, `"action":"updated"`) || !strings.Contains(s, `"title":"Second"`) {
		t.Error(s)
	}
	run("DELETE FROM movies WHERE id='MA'")
	a.s.Hub.Publish(library.Topic)
	if s := next(); !strings.Contains(s, `"action":"deleted"`) || !strings.Contains(s, `"title":"First"`) {
		t.Error(s)
	}

	fresh := admin.want(200, "POST", "/api/bazarr/key", nil)["key"].(string)
	if c, _ := get(status, key); fresh == key || c != 401 {
		t.Error("the old key still works")
	}
	if c, _ := get(status, fresh); c != 200 {
		t.Error("the new key doesn't work")
	}
	admin.want(200, "DELETE", "/api/integrations/"+id, nil)
	if c, _ := get(status, fresh); c != 401 {
		t.Error("open after Bazarr was removed")
	}
	if strings.Contains(a.log.String(), key) || strings.Contains(a.log.String(), fresh) {
		t.Error("the key was logged")
	}
}
