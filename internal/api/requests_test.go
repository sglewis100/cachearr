package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"cachearr/internal/events"
	"cachearr/internal/requests"
)

func (b *browser) requests() requests.Page {
	b.a.t.Helper()
	code, text := b.do("GET", "/api/requests", nil)
	var p requests.Page
	if err := json.Unmarshal([]byte(text), &p); code != 200 || err != nil {
		b.a.t.Fatal(code, text)
	}
	return p
}

func TestRequests(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	admin.want(200, "POST", "/api/integrations", o{"type": "tmdb", "values": o{"api_key": "good"}})
	full, _ := a.user(admin, "fay", "full")
	sam, samID := a.user(admin, "sam", "limited")
	kim, _ := a.user(admin, "kim", "limited")
	look, _ := a.user(admin, "ro", "readonly")

	if _, found := sam.do("GET", "/api/lookup/movies?q=sintel", nil); !strings.Contains(found, "Sintel") {
		t.Fatal(found)
	}
	sintel := o{"kind": "movie", "tmdbId": 45745}
	look.want(403, "POST", "/api/requests", sintel)
	sam.want(403, "POST", "/api/movies", o{"tmdbId": 45745, "profile": "best4k"})
	r := sam.want(200, "POST", "/api/requests", sintel)
	id := r["id"].(string)
	if r["status"] != "pending" || r["title"] != "Sintel" {
		t.Fatal(r)
	}
	sam.want(409, "POST", "/api/requests", sintel)
	sam.want(422, "POST", "/api/requests", o{"kind": "show", "tmdbId": 777, "get": "everything"})
	sam.want(422, "POST", "/api/requests", o{"kind": "song", "tmdbId": 777})
	other := kim.want(200, "POST", "/api/requests", sintel)["id"].(string)
	show := kim.want(200, "POST", "/api/requests", o{"kind": "show", "tmdbId": 777, "get": "first"})["id"].(string)

	// People see only their own, and can't touch anyone else's.
	if l := sam.requests().List; len(l) != 1 || !l[0].Mine {
		t.Errorf("sam sees %+v", l)
	}
	sam.want(403, "POST", "/api/requests/"+id+"/approve", o{"profile": "best4k"})
	sam.want(403, "POST", "/api/requests/"+id+"/decline", o{})
	sam.want(409, "DELETE", "/api/requests/"+other, nil)
	if l := full.requests().List; len(l) != 3 || l[0].ID != id {
		t.Errorf("fay sees %+v", l)
	}

	// What's known about a title is for the person who asked, and those who may approve it.
	for who, code := range map[*browser]int{sam: 200, full: 200, kim: 404, look: 403} {
		if c, text := who.do("GET", "/api/requests/"+id, nil); c != code || c == 200 && (!strings.Contains(text, `"overview"`) || !strings.Contains(text, "Sintel")) {
			t.Error(c, text)
		}
	}
	full.want(403, "GET", "/api/folders?path=/", nil)
	if c, text := admin.do("GET", "/api/folders?path=/t", nil); c != 200 || !strings.Contains(text, `"/tmp"`) {
		t.Error(c, text)
	}

	// One yes settles everyone's requests for the title.
	full.want(422, "POST", "/api/requests/"+id+"/approve", o{"profile": "nothing"})
	full.want(200, "POST", "/api/requests/"+id+"/approve", o{"profile": "best4k"})
	full.want(409, "POST", "/api/requests/"+id+"/approve", o{"profile": "best4k"})
	full.want(409, "POST", "/api/requests/"+other+"/decline", o{})
	for _, b := range []*browser{sam, kim} {
		if l := b.requests().List; l[len(l)-1].Status != "approved" || l[len(l)-1].State != "looking" || l[len(l)-1].DecidedBy != "fay" {
			t.Errorf("%+v", l)
		} else if r := l[len(l)-1]; r.UserID == "" || r.DecidedID == "" || r.UserID == r.DecidedID {
			t.Errorf("nobody to link to: %+v", r)
		}
	}
	// The request leads to the movie now, and people to their settings.
	if _, text := admin.do("POST", "/api/activity/search", o{"actions": []string{"request.created"}}); !strings.Contains(text, `"title":"movies/`) || !strings.Contains(text, `"actorId":"`) {
		t.Error(text)
	}
	sam.want(409, "POST", "/api/requests", sintel) // it's in the library now
	// Others see what was approved, once, but not for whom or by whom. Pending and declined ones stay private.
	lou, _ := a.user(admin, "lou", "limited")
	if _, text := lou.do("GET", "/api/requests", nil); strings.Contains(text, "sam") || strings.Contains(text, "kim") || strings.Contains(text, "fay") {
		t.Error(text)
	}
	if l := lou.requests().List; len(l) != 1 || l[0].Mine || l[0].Status != "approved" || l[0].Title != "Sintel" || l[0].TitleID == "" {
		t.Errorf("%+v", l)
	}
	lou.want(200, "GET", "/api/requests/"+id, nil)
	lou.want(404, "GET", "/api/requests/"+show, nil)

	// The movie's own history says who asked for it and who approved it.
	l := sam.requests().List
	_, text := full.do("GET", "/api/movies/"+l[len(l)-1].TitleID, nil)
	var m struct{ History []events.Event }
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		t.Fatal(err)
	}
	var did []string
	for _, e := range m.History {
		if strings.HasPrefix(e.Action, "request.") {
			did = append(did, e.Actor+" "+e.Action)
		}
	}
	if got := strings.Join(did, ", "); got != "fay request.approved, fay request.approved, kim request.created, sam request.created" {
		t.Error(got)
	}

	full.want(422, "POST", "/api/requests/"+show+"/decline", o{"reason": strings.Repeat("x", 501)})
	full.want(200, "POST", "/api/requests/"+show+"/decline", o{"reason": " Not this one. "})
	if l := kim.requests().List; l[0].Status != "declined" && l[1].Status != "declined" || !strings.Contains(l[0].Reason+l[1].Reason, "Not this one.") {
		t.Errorf("%+v", l)
	}
	again := kim.want(200, "POST", "/api/requests", o{"kind": "show", "tmdbId": 777, "get": "all"})["id"].(string)
	kim.want(200, "DELETE", "/api/requests/"+again, nil)

	// Limits, and approval without asking.
	bunny := o{"kind": "movie", "tmdbId": 10378}
	admin.want(422, "PUT", "/api/settings/requests", o{"limit": -1})
	admin.want(200, "PUT", "/api/settings/requests", o{"limit": 1})
	full.want(403, "PUT", "/api/settings/requests", o{"limit": 5})
	if p := sam.requests(); p.Limit != 1 || p.Used != 1 {
		t.Errorf("%+v", p)
	}
	sam.want(409, "POST", "/api/requests", bunny)
	admin.want(422, "PATCH", "/api/users/"+samID, o{"requestLimit": -2})
	admin.want(200, "PATCH", "/api/users/"+samID, o{"requestLimit": 0, "autoApprove": true})
	if r := sam.want(200, "POST", "/api/requests", bunny); r["status"] != "approved" || r["titleId"] == "" {
		t.Error(r)
	}
	// Whoever leaves takes along what nobody decided. The rest stays, under their name.
	admin.want(200, "PATCH", "/api/users/"+samID, o{"autoApprove": false, "name": "Sam Example"})
	open := sam.want(200, "POST", "/api/requests", o{"kind": "show", "tmdbId": 777, "get": "all"})["id"].(string)
	admin.want(200, "DELETE", "/api/users/"+samID, nil)
	left := 0
	for _, r := range full.requests().List {
		if r.ID == open {
			t.Error("a request nobody decided is still there")
		}
		if r.Username == "sam" {
			left++
			if r.Status != "approved" || r.Name != "Sam Example" || r.UserID != "" || r.Mine || r.DecidedAt == 0 {
				t.Errorf("%+v", r)
			}
		}
	}
	if left != 2 {
		t.Errorf("%d decided requests left, want 2", left)
	}
	full.want(200, "GET", "/api/requests/"+id, nil)
	// Someone new with the same name doesn't inherit them.
	heir, _ := a.user(admin, "sam", "limited")
	for _, r := range heir.requests().List {
		if r.Mine || r.Status != "approved" {
			t.Errorf("%+v", r)
		}
	}
}

// Adding a title some other way answers the requests for it too.
func TestRequestAlreadyAdded(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	admin.want(200, "POST", "/api/integrations", o{"type": "tmdb", "values": o{"api_key": "good"}})
	sam, _ := a.user(admin, "sam", "limited")
	id := sam.want(200, "POST", "/api/requests", o{"kind": "movie", "tmdbId": 45745})["id"].(string)
	admin.want(200, "POST", "/api/movies", o{"tmdbId": 45745, "profile": "best4k"})
	admin.want(409, "POST", "/api/requests/"+id+"/approve", o{"profile": "best4k"})
	if l := sam.requests().List; l[0].Status != "approved" {
		t.Errorf("%+v", l)
	}
}

func TestNotificationSettings(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	full, _ := a.user(admin, "fay", "full")
	o1 := o{"events": []string{"ready"}, "quiet": true, "from": "22:00", "to": "07:00", "digest": false, "at": "09:00"}
	full.want(404, "PUT", "/api/me/notifications/nope", o{"options": o1})
	full.want(200, "PUT", "/api/me/notifications/email", o{"options": o1})
	full.want(409, "POST", "/api/me/notifications", o{"type": "webhook", "values": o{"webhook": "http://192.168.1.1"}})
	if m := full.want(200, "GET", "/api/me/notifications", nil); m["available"] != false || !m["email"].(map[string]any)["options"].(map[string]any)["quiet"].(bool) || len(m["offers"].([]any)) != 1 {
		t.Error(m)
	}
	id := admin.want(200, "POST", "/api/me/notifications", o{"type": "webhook", "values": o{"webhook": "http://192.168.1.1"}})["id"].(string)
	full.want(404, "POST", "/api/me/notifications/"+id+"/test", nil)
	full.want(404, "PUT", "/api/me/notifications/"+id, o{"enabled": false})
	admin.want(200, "DELETE", "/api/me/notifications/"+id, nil)
	full.want(409, "POST", "/api/me/notifications/email/test", nil)
	admin.want(422, "PUT", "/api/settings/address", o{"address": "cachearr.example"})
	if x := admin.want(200, "PUT", "/api/settings/address", o{"address": "https://cachearr.example/"}); x["address"] != "https://cachearr.example" {
		t.Error(x)
	}
}

func TestHomeForEach(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	sam, _ := a.user(admin, "sam", "limited")
	order := func(b *browser) string {
		t.Helper()
		m := b.want(200, "GET", "/api/me/home", nil)
		out := fmt.Sprint(m["own"])
		for _, x := range m["blocks"].([]any) {
			x := x.(map[string]any)
			out += fmt.Sprint(" ", x["id"], x["on"])
		}
		return out
	}
	if got := order(sam); got != "false comingtrue librarytrue viewingtrue" {
		t.Error(got)
	}
	sam.want(403, "GET", "/api/settings/home", nil)
	sam.want(400, "PUT", "/api/me/home", o{"blocks": []o{{"id": "library", "on": true}, {"id": "services", "on": true}}})
	sam.want(200, "PUT", "/api/me/home", o{"blocks": []o{{"id": "library", "on": true}, {"id": "coming", "on": false}, {"id": "viewing", "on": true}}})
	admin.want(200, "PUT", "/api/settings/home", []o{{"id": "coming", "on": true}, {"id": "library", "on": false}, {"id": "services", "on": true}, {"id": "playing", "on": true}, {"id": "viewing", "on": true}})
	if got := order(sam); got != "true librarytrue comingfalse viewingtrue" {
		t.Error(got)
	}
	if got := order(admin); got != "false comingtrue libraryfalse servicestrue playingtrue viewingtrue" {
		t.Error(got)
	}
	sam.want(200, "PUT", "/api/me/home", o{"blocks": nil})
	if got := order(sam); got != "false comingtrue libraryfalse viewingtrue" {
		t.Error(got)
	}
}

// What someone watched is only theirs, whatever anyone's role is.
func TestViewingIsPrivate(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	sam, _ := a.user(admin, "sam", "readonly")
	sam.want(200, "PUT", "/api/me/tracking", o{"on": true, "marks": true})
	var id string
	if err := a.db.QueryRow("SELECT id FROM users WHERE username='sam'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec("INSERT INTO viewings(id,user_id,what,kind,title,server,at,finished) VALUES('V',?,'movies 1','movie','Charade','Plex',1,1)", id); err != nil {
		t.Fatal(err)
	}
	if h := sam.want(200, "GET", "/api/me/viewings", nil); len(h["items"].([]any)) != 1 {
		t.Error(h)
	}
	if h := admin.want(200, "GET", "/api/me/viewings", nil); len(h["items"].([]any)) != 0 {
		t.Error("an admin sees it:", h)
	}
	admin.want(404, "DELETE", "/api/me/viewings/V", nil)
	sam.want(403, "GET", "/api/viewers", nil)
	sam.want(403, "PUT", "/api/viewers", o{"server": "x", "account": "a", "user": id})
	sam.want(422, "GET", "/api/me/viewings?from=soon", nil)
	sam.want(404, "PUT", "/api/me/trackers/simkl", o{"values": o{}})
	sam.want(409, "PUT", "/api/me/trackers/yamtrack", o{"values": o{"url": "http://192.0.2.1", "token": "t"}})
	sam.want(200, "DELETE", "/api/me/viewings/V", nil)
}
