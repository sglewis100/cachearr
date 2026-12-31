package api

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"cachearr/internal/fake"
	"cachearr/internal/lists"
)

func (b *browser) get(path string, out any) {
	b.a.t.Helper()
	code, text := b.do("GET", path, nil)
	if err := json.Unmarshal([]byte(text), out); code != 200 || err != nil {
		b.a.t.Fatal(path, code, text)
	}
}

func (b *browser) titles(id string) map[string]*lists.Title {
	b.a.t.Helper()
	var x lists.Titles
	b.get("/api/lists/"+id, &x)
	if x.Trouble != "" {
		b.a.t.Error(id, x.Trouble)
	}
	out := map[string]*lists.Title{}
	for _, t := range x.Items {
		out[t.Title] = t
	}
	return out
}

func TestLists(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	var o0 lists.Overview
	if admin.get("/api/lists", &o0); o0.Ready || o0.Titles || len(o0.Lists) != 0 {
		t.Errorf("without a source: %+v", o0)
	}
	admin.want(409, "GET", "/api/lists/movie-popular", nil)
	admin.want(200, "POST", "/api/integrations", o{"type": "tmdb", "values": o{"api_key": "good"}})
	admin.want(200, "POST", "/api/integrations", o{"type": "mdblist", "values": o{"api_key": "good"}})
	sam, _ := a.user(admin, "sam", "limited")
	look, _ := a.user(admin, "ro", "readonly")

	var all lists.Overview
	if admin.get("/api/lists", &all); !all.Ready || !all.Titles || len(all.Lists) != 14 || all.May != "add" || !all.Approve || all.Linked {
		t.Fatalf("%+v", all)
	}
	x := admin.titles("movie-popular")
	if len(x) != 3 || x["Sintel"].ID != "" || x["Sintel"].Poster != "list.jpg" || x["Sintel"].Genres[0] != "Science Fiction" || x["Tomorrow's Film"].State != "unreleased" {
		t.Errorf("%+v", x["Sintel"])
	}
	// A picture that's kept anywhere but at TMDB isn't used, but looked up there.
	if s := look.titles("show-trending")["Open Show"]; s == nil || s.Kind != "show" || s.Poster == "" || s.Poster == "p.jpg" {
		t.Errorf("%+v", s)
	}

	// One copy serves everybody.
	asked := func() (n int) { a.w.Set(func(w *fake.World) { n = len(w.AskedLists) }); return }
	n := asked()
	sam.titles("movie-popular")
	look.titles("movie-popular")
	if asked() != n {
		t.Error("asked again:", a.w.AskedLists[n:])
	}
	// Each option has a copy of its own, and the choice stays.
	if len(sam.titles("movie-justwatch")) != 1 {
		t.Error("the chart has a title without a number")
	}
	sam.want(200, "PUT", "/api/me/lists/movie-justwatch", o{"choice": o{"period": "30", "service": "nfx", "country": "Mars"}})
	sam.titles("movie-justwatch")
	if last := a.w.AskedLists[len(a.w.AskedLists)-1]; !strings.HasSuffix(last, "/movie?30nfx") {
		t.Error(last)
	}
	var mine lists.Overview
	if sam.get("/api/lists", &mine); mine.Lists[0].Choice["period"] != "30" || mine.Lists[0].Choice["country"] != "US" || mine.May != "request" || mine.Approve {
		t.Errorf("%+v", mine.Lists[0])
	}
	sam.want(404, "PUT", "/api/me/lists/nothing", o{"choice": o{}})

	// What the button can do.
	r := sam.want(200, "POST", "/api/requests", o{"kind": "movie", "tmdbId": 45745})["id"].(string)
	if s := sam.titles("movie-popular")["Sintel"]; s.Request == nil || !s.Request.Mine || s.Request.ID != r {
		t.Errorf("%+v", s)
	}
	if s := admin.titles("movie-popular")["Sintel"]; s.Request == nil || s.Request.Mine || s.Request.ID != r {
		t.Errorf("%+v", s)
	}
	if s := look.titles("movie-popular")["Sintel"]; s.Request != nil { // nobody else's business
		t.Errorf("%+v", s.Request)
	}
	admin.want(200, "POST", "/api/requests/"+r+"/decline", o{"reason": "No."})
	if s := sam.titles("movie-popular")["Sintel"]; s.Request != nil || !s.Declined {
		t.Errorf("%+v", s)
	}
	admin.want(200, "PUT", "/api/settings/requests", o{"limit": 1})
	sam.want(200, "POST", "/api/requests", o{"kind": "movie", "tmdbId": 45745})
	if sam.get("/api/lists", &mine); mine.Until < time.Now().Add(6*24*time.Hour).Unix() {
		t.Errorf("until %d", mine.Until)
	}
	admin.want(200, "POST", "/api/movies", o{"tmdbId": 45745, "profile": "best4k"})
	if s := look.titles("movie-popular")["Sintel"]; s.ID == "" || s.State != "missing" {
		t.Errorf("%+v", s)
	}
	if s := sam.titles("movie-popular")["Sintel"]; s.Request != nil || s.Declined {
		t.Errorf("%+v", s)
	}

	// People arrange their own page, and admins say what there is.
	sam.want(200, "PUT", "/api/me/lists", o{"order": []o{{"id": "show-popular", "on": true}, {"id": "movie-popular", "on": false}}})
	if sam.get("/api/lists", &mine); mine.Lists[0].ID != "show-popular" || mine.Lists[1].ID != "movie-popular" || mine.Lists[1].On || len(mine.Lists) != 14 {
		t.Errorf("%+v", mine.Lists[:2])
	}
	sam.want(403, "PUT", "/api/settings/lists", o{"off": []string{}})
	admin.want(200, "PUT", "/api/settings/lists", o{"off": []string{"show-popular", "nonsense"}})
	if sam.get("/api/lists", &mine); mine.Lists[0].ID != "movie-popular" || len(mine.Lists) != 13 {
		t.Errorf("%+v", mine.Lists[0])
	}
	sam.want(404, "GET", "/api/lists/show-popular", nil)

	// Lists from someone's own account are theirs alone, and start turned off.
	sam.want(200, "PUT", "/api/me/tracking", o{"on": true, "marks": true})
	sam.want(200, "PUT", "/api/me/trackers/mdblist", o{"values": o{"api_key": "good"}})
	if sam.get("/api/lists", &mine); !mine.Linked || len(mine.Lists) != 15 {
		t.Fatalf("%+v", mine)
	}
	if l := mine.Lists[13:]; l[0].Name != "Rainy days" || l[0].On || l[0].By != "" || l[1].By != "kim" || !l[1].Own {
		t.Errorf("%+v", l)
	}
	if x := sam.titles("own-21"); len(x) != 2 {
		t.Errorf("%+v", x)
	}
	sam.want(404, "GET", "/api/lists/own-99", nil)
	look.want(404, "GET", "/api/lists/own-21", nil)

	// An older copy stays when the site is down, with what went wrong.
	if _, err := a.db.Exec("UPDATE list_copies SET at=1,tried=1"); err != nil {
		t.Fatal(err)
	}
	a.w.Set(func(w *fake.World) { w.Down = map[string]bool{"mdblist": true} })
	var old lists.Titles
	if look.get("/api/lists/movie-popular", &old); len(old.Items) != 3 || old.Trouble == "" || old.At != 1 {
		t.Errorf("%+v", old)
	}
}

func TestCollections(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	admin.want(200, "POST", "/api/integrations", o{"type": "tmdb", "values": o{"api_key": "good"}})
	admin.want(200, "POST", "/api/integrations", o{"type": "mdblist", "values": o{"api_key": "good"}})
	var found []lists.Collection
	if admin.get("/api/collections?q=open", &found); len(found) != 1 || found[0].Name != "Open Movies" || found[0].ID != "tmdb-77" {
		t.Fatalf("%+v", found)
	}
	var one lists.Opened
	if admin.get("/api/collections/tmdb-77", &one); one.Name != "Open Movies" || one.Total != 3 || one.Have != 0 || one.Items[0].Title != "Big Buck Bunny" || one.May != "add" {
		t.Fatalf("%+v", one)
	}
	for _, bad := range []string{"tmdb-78", "tmdb-", "tmdb-077", "mdblist-6", "other-1"} {
		admin.want(404, "GET", "/api/collections/"+bad, nil)
	}
	admin.want(200, "POST", "/api/movies", o{"tmdbId": 10378, "profile": "best4k"})
	stop := a.run()
	defer stop()
	for range 200 { // the job finds what the library's titles belong to
		if admin.get("/api/collections", &found); len(found) == 2 && found[0].Total > 0 && found[1].Total > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(found) != 2 || found[0].Name != "Blender Universe" || found[0].Total != 2 || found[0].Have != 1 || found[1].Name != "Open Movies" || found[1].Have != 1 {
		t.Fatalf("%+v", found)
	}
	if admin.get("/api/collections/"+found[0].ID, &one); len(one.Items) != 2 || one.Items[1].Kind != "show" || one.Items[0].ID == "" {
		t.Errorf("%+v", one)
	}
}

func TestAwards(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	var list []lists.Award
	admin.get("/api/awards", &list)
	if len(list) != 10 {
		t.Fatalf("%+v", list)
	}
	winner := func(id string, year int, category string) string {
		var y lists.Year
		admin.get(fmt.Sprintf("/api/awards/%s/%d", id, year), &y)
		n := slices.IndexFunc(y.Categories, func(c lists.Category) bool { return c.Name == category })
		if n < 0 || !y.Categories[n].Items[0].Won {
			t.Errorf("%s %d has no %s", id, year, category)
			return ""
		}
		return y.Categories[n].Items[0].Title
	}
	for _, x := range []struct {
		id       string
		year     int
		category string
		title    string
	}{{"oscars", 1998, "Best Picture", "Titanic"}, {"globes", 2009, "Best Picture – Drama", "Slumdog Millionaire"}, {"bafta", 2024, "Best Film", "Oppenheimer"}, {"emmys", 2011, "Drama Series", "Mad Men"},
		{"cannes", 1994, "Palme d'Or", "Pulp Fiction"}, {"venice", 2019, "Golden Lion", "Joker"}, {"berlin", 2002, "Golden Bear", "Bloody Sunday"}, {"tiff", 2008, "People's Choice Award", "Slumdog Millionaire"}, {"razzies", 2004, "Worst Picture", "Gigli"}} {
		if got := winner(x.id, x.year, x.category); got != x.title {
			t.Errorf("%s %d: %q", x.id, x.year, got)
		}
	}
	admin.want(404, "GET", "/api/awards/oscars/1900", nil)
	admin.want(404, "GET", "/api/awards/tony/2020", nil)
}
