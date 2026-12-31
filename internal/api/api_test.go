package api

import (
	"bufio"
	"bytes"
	"cachearr/internal/timing"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/appbackup"
	"cachearr/internal/arr"
	"cachearr/internal/auth"
	"cachearr/internal/bazarr"
	"cachearr/internal/channels"
	"cachearr/internal/db"
	"cachearr/internal/debrid"
	"cachearr/internal/fake"
	"cachearr/internal/imports"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/library"
	"cachearr/internal/lists"
	"cachearr/internal/live"
	"cachearr/internal/mdblist"
	"cachearr/internal/notify"
	"cachearr/internal/preview"
	"cachearr/internal/requests"
	"cachearr/internal/secret"
	"cachearr/internal/tmdb"
	"cachearr/internal/trackers"
	"cachearr/internal/viewing"
)

type app struct {
	w   *fake.World
	svc string // the address where it answers for every service
	t   *testing.T
	db  *sql.DB
	srv *httptest.Server
	s   *Server
	log *bytes.Buffer
	run func() (stop func())
}

type browser struct {
	a *app
	c *http.Client
}

func newApp(t *testing.T) *app {
	d, err := db.Open(t.Context(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	w := &fake.World{}
	svc := httptest.NewServer(w.Handler())
	t.Cleanup(svc.Close)
	box, _ := secret.New(make([]byte, 32))
	reg := adapter.NewRegistry()
	debrid.Register(reg, map[string]string{"torbox": svc.URL, "realdebrid": svc.URL, "alldebrid": svc.URL})
	buf := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(buf, nil))
	q := jobs.New(d, log)
	q.Poll = 10 * time.Millisecond
	hub := live.New()
	tmdb.Register(reg, svc.URL)
	bazarr.Register(reg)
	mdblist.Register(reg, svc.URL+"/mdblist")
	own := adapter.NewRegistry()
	channels.Own(own)
	conn := integrations.New(d, box, reg, q, hub)
	lib := library.New(d, conn, q, hub, log, t.TempDir())
	users := auth.New(d, box)
	asked := requests.New(d, lib, hub)
	charts := lists.New(d, conn, lib, asked, q, hub, log)
	watched := viewing.New(d, box, trackers.NewRegistry(map[string]string{"mdblist": svc.URL + "/mdblist"}), conn, users, q, hub, log)
	charts.Own = watched.Lister
	times, err := timing.New(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	conn.Timing, lib.Timing, watched.Timing, times.Changed = times, times, times, q.Retime
	s := &Server{Notify: notify.New(d, box, own, conn, users, hub, log), Viewing: watched, Lists: charts, Timing: times, Requests: asked, DB: d, Auth: users, Registry: reg, Hub: hub, Jobs: q, Arr: arr.New(d, box, lib, hub, log, func(ctx context.Context) (bool, error) {
		list, err := conn.Ready(ctx, adapter.Subtitles)
		return len(list) > 0, err
	}), Log: log, Version: "test", SetupCode: "ABCD-EFGH",
		Integrations: conn, Library: lib, Imports: imports.New(d, conn, lib, hub, log), Copies: appbackup.New(d, box, conn, hub, log, t.TempDir(), "test"),
		Web: fstest.MapFS{"index.html": {Data: []byte("<html>app")}, "assets/a-1.js": {Data: []byte("js")}}}
	a := &app{t: t, db: d, s: s, w: w, svc: svc.URL, log: buf, srv: httptest.NewServer(s.Handler())}
	t.Cleanup(a.srv.Close)
	a.run = func() func() {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { q.Run(ctx, 2); close(done) }()
		return func() { cancel(); <-done }
	}
	return a
}

func (a *app) browser() *browser {
	j, _ := cookiejar.New(nil)
	return &browser{a, &http.Client{Jar: j}}
}

func (b *browser) do(method, path string, body any, headers ...string) (int, string) {
	b.a.t.Helper()
	var r io.Reader
	if body != nil {
		x, _ := json.Marshal(body)
		r = bytes.NewReader(x)
	}
	req, _ := http.NewRequest(method, b.a.srv.URL+path, r)
	if strings.HasPrefix(path, "/api/setup") {
		req.Header.Set("X-Setup-Code", "abcd efgh") // as someone may type it
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := b.c.Do(req)
	if err != nil {
		b.a.t.Fatal(err)
	}
	defer res.Body.Close()
	x, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(x)
}

func (b *browser) want(code int, method, path string, body any) map[string]any {
	b.a.t.Helper()
	got, text := b.do(method, path, body)
	if got != code {
		b.a.t.Fatalf("%s %s: %d, want %d: %s", method, path, got, code, text)
	}
	out := map[string]any{}
	json.Unmarshal([]byte(text), &out)
	return out
}

type o = map[string]any

const pw = "correct horse"

func (a *app) admin() *browser {
	b := a.browser()
	b.want(200, "POST", "/api/setup", o{"username": "Boss", "password": pw})
	return b
}

func (a *app) user(admin *browser, name, role string) (*browser, string) {
	id := admin.want(200, "POST", "/api/users", o{"username": name, "password": pw, "role": role})["id"].(string)
	b := a.browser()
	b.want(200, "POST", "/api/session", o{"username": name, "password": pw})
	return b, id
}

// The milestone's goal, start to finish.
func TestAddAccountAndSeeHealth(t *testing.T) {
	a := newApp(t)
	stop := a.run()
	defer stop()
	b := a.browser()
	if b.want(200, "GET", "/api/status", nil)["setupRequired"] != true {
		t.Fatal("setup should be needed")
	}
	b = a.admin()
	if h := b.want(200, "POST", "/api/integrations/test", o{"type": "torbox", "values": o{"api_key": "nope"}}); h["state"] != "error" {
		t.Errorf("bad key: %v", h)
	}
	i := b.want(200, "POST", "/api/integrations", o{"type": "torbox", "values": o{"api_key": "good"}})
	id := i["id"].(string)
	var got string
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end) && !strings.Contains(got, `"state":"ok"`); time.Sleep(20 * time.Millisecond) {
		_, got = b.do("GET", "/api/integrations", nil)
	}
	if !strings.Contains(got, `"state":"ok"`) || !strings.Contains(got, `"Pro"`) {
		t.Fatalf("health never arrived: %s", got)
	}
	// Renaming keeps the saved key; a test with no key uses it too.
	b.want(200, "PATCH", "/api/integrations/"+id, o{"name": "Main"})
	if h := b.want(200, "POST", "/api/integrations/"+id+"/test", o{"values": o{}}); h["state"] != "ok" {
		t.Errorf("saved key not used: %v", h)
	}
	b.want(422, "PATCH", "/api/integrations/"+id, o{"values": o{"api_key": ""}})
	b.want(422, "POST", "/api/integrations", o{"type": "realdebrid", "name": "main", "values": o{"api_key": "good"}})
	b.want(422, "POST", "/api/integrations", o{"type": "realdebrid", "values": o{"api_key": "good", "extra": "x"}})
	b.want(422, "POST", "/api/integrations", o{"type": "nothing", "values": o{}})
	two := b.want(200, "POST", "/api/integrations", o{"type": "realdebrid", "values": o{"api_key": "good"}})["id"].(string)
	b.want(200, "PUT", "/api/integrations/order", o{"kind": "debrid", "ids": []string{two, id}})
	if _, l := b.do("GET", "/api/integrations", nil); strings.Index(l, two) > strings.Index(l, id) {
		t.Error("order not saved")
	}
	for _, ids := range [][]string{{two}, {two, two}, {two, id, "x"}} {
		b.want(422, "PUT", "/api/integrations/order", o{"kind": "debrid", "ids": ids})
	}
	b.want(200, "DELETE", "/api/integrations/"+id, nil)
	b.want(404, "DELETE", "/api/integrations/"+id, nil)
}

func TestKeysNeverLeave(t *testing.T) {
	a := newApp(t)
	b := a.admin()
	const k = "SUPER-secret-key-1"
	id := b.want(200, "POST", "/api/integrations", o{"type": "torbox", "values": o{"api_key": k}})["id"].(string)
	b.want(200, "POST", "/api/integrations/"+id+"/check", nil)
	all := ""
	for _, r := range a.s.routes() {
		if r.method == "GET" && r.path != "/api/stream" {
			_, x := b.do("GET", r.path, nil)
			all += x
		}
	}
	var raw []byte
	a.db.QueryRow("SELECT secrets FROM integrations").Scan(&raw)
	var rest string
	a.db.QueryRow("SELECT (SELECT group_concat(payload||last_error) FROM jobs)||(SELECT group_concat(action||subject||detail) FROM events)||(SELECT settings||health FROM integrations)").Scan(&rest)
	if rest == "" || len(raw) == 0 {
		t.Fatal("nothing to check")
	}
	for where, x := range map[string]string{"API": all, "encrypted column": string(raw), "database": rest, "log": a.log.String()} {
		if strings.Contains(x, k) {
			t.Errorf("key found in %s", where)
		}
	}
	if !strings.Contains(all, `"secretsSet":["api_key"]`) {
		t.Error("the form needs to know a key is saved")
	}
}

// Every route is tried by every role, so a new route can't be left open by accident.
func TestEveryRouteForEveryRole(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	open := []string{"/api/health", "/api/status", "/api/setup", "/api/session", "/api/setup/upload", "/api/setup/restore"}
	roles := map[string]*browser{"": a.browser(), "admin": admin}
	for _, r := range []string{"full", "limited", "readonly"} {
		roles[r], _ = a.user(admin, "user-"+r, r)
	}
	may := map[string][]auth.Permission{}
	list, err := a.s.Auth.Roles(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range list {
		may[r.ID] = r.Permissions
	}
	for _, r := range a.s.routes() {
		if r.need == public {
			if !slices.Contains(open, r.path) {
				t.Errorf("%s is public", r.path)
			}
			continue
		}
		for role, b := range roles {
			allowed := role != "" && (r.need == signedIn || slices.Contains(may[role], r.need))
			if allowed { // allowed calls are covered by the other tests
				continue
			}
			want := 403
			if role == "" {
				want = 401
			}
			if got, _ := b.do(r.method, strings.ReplaceAll(r.path, "{id}", "x"), o{}); got != want {
				t.Errorf("%s %s as %q: %d, want %d", r.method, r.path, role, got, want)
			}
		}
	}
	for role, denied := range map[string][]auth.Permission{
		"full":     {auth.ManageIntegrations, auth.ManageSystem, auth.ManageUsers},
		"limited":  {auth.AutoApprove, auth.ApproveRequests, auth.ManageLibrary, auth.ManageBlacklist, auth.ManageIntegrations, auth.ManageSystem, auth.ManageUsers},
		"readonly": {auth.CreateRequests, auth.AutoApprove, auth.ApproveRequests, auth.ManageLibrary, auth.ManageBlacklist, auth.ManageIntegrations, auth.ManageSystem, auth.ManageUsers},
	} {
		if len(may[role])+len(denied) != len(may["admin"]) {
			t.Errorf("%s has %v", role, may[role])
		}
		for _, p := range denied {
			if slices.Contains(may[role], p) {
				t.Errorf("%s must not have %s", role, p)
			}
		}
	}
}

func TestSetupOnlyOnce(t *testing.T) {
	a := newApp(t)
	b := a.browser()
	b.want(422, "POST", "/api/setup", o{"username": "Boss", "password": "short"})
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for _, n := range []string{"one", "two", "three", "four"} {
		wg.Go(func() {
			if code, _ := a.browser().do("POST", "/api/setup", o{"username": n, "password": pw}); code == 200 {
				mu.Lock()
				won++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if won != 1 {
		t.Errorf("%d admins created", won)
	}
	b.want(409, "POST", "/api/setup", o{"username": "late", "password": pw})
}

func TestUsersAndSessions(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	me := admin.want(200, "GET", "/api/me", nil)["id"].(string)
	admin.want(409, "PATCH", "/api/users/"+me, o{"role": "full"})
	admin.want(409, "PATCH", "/api/users/"+me, o{"disabled": true})
	admin.want(409, "DELETE", "/api/users/"+me, nil)
	if admin.want(200, "GET", "/api/me", nil)["role"] != "admin" {
		t.Fatal("a refused change was saved")
	}
	admin.want(422, "POST", "/api/users", o{"username": "BOSS", "password": pw, "role": "full"})
	admin.want(422, "POST", "/api/users", o{"username": "x1", "password": pw, "role": "king"})

	u, id := a.user(admin, "sam", "limited")
	other := a.browser()
	other.want(200, "POST", "/api/session", o{"username": "SAM", "password": pw})
	u.want(422, "PUT", "/api/me/password", o{"current": "wrong", "password": "another pass"})
	u.want(200, "PUT", "/api/me/password", o{"current": pw, "password": "another pass"})
	u.want(200, "GET", "/api/me", nil)
	other.want(401, "GET", "/api/me", nil)
	other.want(401, "POST", "/api/session", o{"username": "sam", "password": pw})

	admin.want(200, "PATCH", "/api/users/"+id, o{"role": "admin"})
	u.want(200, "GET", "/api/users", nil) // role changes apply at once
	admin.want(200, "PATCH", "/api/users/"+id, o{"disabled": true})
	u.want(401, "GET", "/api/me", nil)
	other.want(401, "POST", "/api/session", o{"username": "sam", "password": "another pass"})
	admin.want(200, "DELETE", "/api/users/"+id, nil)

	c := a.browser()
	c.want(200, "POST", "/api/session", o{"username": "boss", "password": pw})
	c.want(200, "DELETE", "/api/session", nil)
	var signedOut int
	if a.db.QueryRow("SELECT COUNT(*) FROM events WHERE action='user.signed_out' AND actor='Boss'").Scan(&signedOut); signedOut != 1 {
		t.Error("sign-outs recorded:", signedOut)
	}
	c.want(401, "GET", "/api/me", nil)
	if _, x := admin.do("GET", "/api/activity", nil); !strings.Contains(x, "user.role_changed") || strings.Contains(x, pw) {
		t.Errorf("history: %s", x)
	}
}

func TestGuessingIsSlowed(t *testing.T) {
	a := newApp(t)
	a.admin()
	b := a.browser()
	for range 5 {
		b.want(401, "POST", "/api/session", o{"username": "boss", "password": "guess guess"})
	}
	b.want(429, "POST", "/api/session", o{"username": "boss", "password": pw})
	b.want(429, "POST", "/api/session", o{"username": "nobody", "password": pw}) // the address waits too
}

// Behind a trusted proxy, one visitor's guesses don't slow down the others. Nobody else is believed about
// where they are.
func TestGuessingBehindAProxy(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	b := a.browser()
	who := "nobody"
	try := func(want int, password, from string) {
		t.Helper()
		if code, text := b.do("POST", "/api/session", o{"username": who, "password": password}, "X-Forwarded-For", from); code != want {
			t.Fatalf("%s from %q: %d, want %d: %s", password, from, code, want, text)
		}
	}
	for n := range 5 { // a new claim each time, but it's the same address
		try(401, "guess guess", fmt.Sprintf("203.0.113.%d", n))
	}
	who = "boss"
	try(429, pw, "203.0.113.77")
	if v := admin.want(200, "PUT", "/api/settings/proxies", o{"proxies": []string{" 127.0.0.1 ", "::1", "127.0.0.1"}}); len(v["proxies"].([]any)) != 2 || v["you"] != "127.0.0.1" {
		t.Error(v)
	}
	try(200, pw, "203.0.113.77")
	for range 5 {
		try(401, "guess guess", "198.51.100.9, 203.0.113.5") // only the last was written by the proxy
	}
	try(429, pw, "198.51.100.200, 203.0.113.5")
	try(429, pw, "203.0.113.6") // guesses at one account count together, wherever they come from
	if code, text := b.do("POST", "/api/session", o{"username": "someone", "password": pw}, "X-Forwarded-For", "203.0.113.6"); code != 401 {
		t.Error("other accounts and addresses go on:", code, text)
	}
	if code, text := admin.do("POST", "/api/session", o{"username": "boss", "password": pw}, "X-Forwarded-For", "203.0.113.6"); code != 200 {
		t.Error("a browser that was here before isn't kept waiting by strangers:", code, text)
	}
	for _, bad := range []string{"0.0.0.0/0", "300.1.1.1", "http://swag", "a b"} {
		admin.want(422, "PUT", "/api/settings/proxies", o{"proxies": []string{bad}})
	}
	admin.want(200, "PUT", "/api/settings/proxies", o{"proxies": []string{"no-such-container.invalid"}})
	if _, text := admin.do("GET", "/api/settings/proxies", nil, "X-Forwarded-For", "203.0.113.5"); !strings.Contains(text, `"through":"127.0.0.1"`) {
		t.Error(text)
	}
}

func TestBrowserProtections(t *testing.T) {
	a := newApp(t)
	b := a.admin()
	if code, _ := b.do("PUT", "/api/settings/appearance", o{"mode": "day", "skin": "standby"}, "Sec-Fetch-Site", "cross-site"); code != 403 {
		t.Errorf("request from another site: %d", code)
	}
	b.want(400, "PUT", "/api/settings/appearance", o{"mode": "day", "skin": "standby", "x": 1})
	arranged := []o{{"id": "library", "on": true}, {"id": "playing", "on": false}, {"id": "coming", "on": true}, {"id": "services", "on": true}, {"id": "viewing", "on": true}}
	b.want(400, "PUT", "/api/settings/home", arranged[:3])
	b.want(400, "PUT", "/api/settings/home", append(slices.Clone(arranged[:4]), o{"id": "library", "on": true}))
	b.want(200, "PUT", "/api/settings/home", arranged)
	if _, x := b.do("GET", "/api/settings/home", nil); !strings.HasPrefix(x, `[{"id":"library","on":true},{"id":"playing","on":false}`) {
		t.Errorf("home: %v", x)
	}
	b.want(422, "PUT", "/api/settings/appearance", o{"mode": "day", "skin": "<script>"})
	b.want(200, "PUT", "/api/settings/appearance", o{"mode": "night", "skin": "slate"})
	b.want(200, "PUT", "/api/me/appearance", o{"mode": "", "skin": ""})
	if x := b.want(200, "GET", "/api/status", nil)["appearance"].(o); x["mode"] != "night" || x["skin"] != "slate" {
		t.Errorf("%v", x)
	}
	res, _ := http.Post(a.srv.URL+"/api/session", "application/json", strings.NewReader(`{"username":"boss","password":"`+pw+`"}`))
	c := res.Cookies()[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || res.Header.Get("Content-Security-Policy") == "" {
		t.Errorf("%+v", c)
	}
	for path, want := range map[string]struct {
		code int
		body string
	}{"/": {200, "app"}, "/settings/users": {200, "app"}, "/assets/a-1.js": {200, "js"}, "/assets/old.js": {404, ""}, "/api/nope": {404, "Not found"}, "/..%2f..%2fetc/passwd": {200, "app"}} {
		if code, body := b.do("GET", path, nil); code != want.code || !strings.Contains(body, want.body) {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}
}

func TestLiveUpdates(t *testing.T) {
	a := newApp(t)
	b := a.admin()
	res, err := b.c.Get(a.srv.URL + "/api/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	sc := bufio.NewScanner(res.Body)
	sc.Scan() // greeting: the page is now subscribed
	b.want(200, "POST", "/api/integrations", o{"type": "torbox", "values": o{"api_key": "good"}})
	timer := time.AfterFunc(5*time.Second, func() { res.Body.Close() })
	defer timer.Stop()
	for sc.Scan() {
		if sc.Text() == "data: integrations" {
			return
		}
	}
	t.Fatal("no update arrived")
}

func TestTwoStepSignIn(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	u, id := a.user(admin, "sam", "limited")
	u.want(422, "POST", "/api/me/two-factor", o{"current": "wrong"})
	secret := u.want(200, "POST", "/api/me/two-factor", o{"current": pw})["secret"].(string)
	u.want(422, "POST", "/api/me/two-factor/confirm", o{"code": "12"})
	keys := u.want(200, "POST", "/api/me/two-factor/confirm", o{"code": auth.CodeForTest(secret, time.Now())})["keys"].([]any)
	if len(keys) != 10 {
		t.Fatalf("%d keys", len(keys))
	}
	b := a.browser()
	in := o{"username": "sam", "password": pw}
	if b.want(200, "POST", "/api/session", in)["needsCode"] != true {
		t.Fatal("no code asked for")
	}
	b.want(401, "GET", "/api/me", nil) // the password alone gives no access
	in["code"] = "nonsense"
	b.want(422, "POST", "/api/session", in)
	in["code"] = keys[0]
	b.want(200, "POST", "/api/session", in)
	if me := b.want(200, "GET", "/api/me", nil); me["twoFactor"] != true || me["recoveryKeysLeft"] != 9.0 {
		t.Errorf("%v", me)
	}
	_, all := admin.do("GET", "/api/users", nil)
	_, log := admin.do("GET", "/api/activity", nil)
	for _, x := range []string{secret, keys[0].(string), keys[1].(string)} {
		if strings.Contains(all+log+a.log.String(), x) {
			t.Error("a secret or recovery key was exposed")
		}
	}
	admin.want(200, "PATCH", "/api/users/"+id, o{"resetTwoFactor": true})
	b.want(401, "GET", "/api/me", nil)
	delete(in, "code")
	if b.want(200, "POST", "/api/session", in)["username"] != "sam" {
		t.Error("reset didn't work")
	}
}

func TestMovieRoles(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	admin.want(409, "GET", "/api/lookup/movies?q=bunny", nil) // no TMDB key yet
	admin.want(200, "POST", "/api/integrations", o{"type": "tmdb", "values": o{"api_key": "good"}})
	if _, x := admin.do("GET", "/api/lookup/movies?q=bunny", nil); !strings.Contains(x, "Big Buck Bunny") {
		t.Error(x)
	}
	id := admin.want(200, "POST", "/api/movies", o{"tmdbId": 10378, "profile": "balanced"})["id"].(string)
	admin.want(409, "POST", "/api/movies", o{"tmdbId": 10378, "profile": "balanced"})
	admin.want(422, "PATCH", "/api/movies/"+id, o{"profile": "huge"})
	mine := admin.want(200, "POST", "/api/profiles", o{"name": "Travel", "base": "small", "maxGB": 5, "rules": []o{{"kind": "source", "value": "Remux", "block": true}}})["id"].(string)
	admin.want(422, "PUT", "/api/profiles/"+mine, o{"name": "", "base": "small", "maxGB": 5})
	admin.want(200, "PUT", "/api/profiles/"+mine, o{"name": "Trips", "base": "small", "maxGB": 6})
	view, _ := a.user(admin, "viewer", "readonly")
	for _, r := range [][2]string{{"POST", "/api/profiles"}, {"PUT", "/api/profiles/" + mine}, {"DELETE", "/api/profiles/" + mine}, {"POST", "/api/profiles/restore"}, {"POST", "/api/profiles/small/reset"}, {"GET", "/api/profiles/kinds"}} {
		view.want(403, r[0], r[1], o{})
	}
	admin.want(200, "DELETE", "/api/profiles/"+mine, nil)
	admin.want(422, "DELETE", "/api/profiles/balanced", nil) // the movie uses it
	admin.want(200, "DELETE", "/api/profiles/small", nil)
	admin.want(200, "POST", "/api/profiles/small/reset", o{})
	admin.want(200, "POST", "/api/profiles/restore", o{})
	if view.want(200, "GET", "/api/movies/"+id, nil)["profile"] != "balanced" {
		t.Error("a viewer can't see the library")
	}
	if code, x := view.do("GET", "/api/art/w342/poster.jpg", nil); code != 200 || !strings.HasPrefix(x, "\x89PNG") {
		t.Error("no picture", code)
	}
	admin.want(404, "GET", "/api/art/w9999/poster.jpg", nil)
	for _, r := range [][2]string{{"POST", "/api/movies"}, {"PATCH", "/api/movies/" + id}, {"DELETE", "/api/movies/" + id}, {"POST", "/api/movies/" + id + "/search"}, {"POST", "/api/movies/" + id + "/refresh"}, {"POST", "/api/shows/" + id + "/refresh"}, {"GET", "/api/lookup/movies?q=x"}, {"PUT", "/api/settings/library"}} {
		view.want(403, r[0], r[1], o{})
	}
	if n := admin.want(200, "GET", "/api/naming", nil)["movies"].(map[string]any); n["now"] != "everywhere" || len(n["profiles"].([]any)) != 4 {
		t.Error(n)
	}
	style := o{"name": "Short", "folder": "{Title} {tmdb-{TmdbId}}", "file": "{Title}", "several": "range", "colon": "smart", "spaces": " "}
	short := admin.want(200, "PUT", "/api/naming/movies", style)["id"].(string)
	admin.want(422, "PUT", "/api/naming/movies", o{"name": "Bad"})
	admin.want(404, "PUT", "/api/naming/books", style)
	style["kind"] = "movies"
	if n := admin.want(200, "POST", "/api/naming/preview", style); n["folder"] == "" {
		t.Error(n)
	}
	admin.want(200, "POST", "/api/naming/movies/use", o{"id": short})
	admin.want(200, "GET", "/api/naming/movies/changes", nil)
	admin.want(409, "POST", "/api/naming/movies/rename", o{}) // nothing has a file yet
	admin.want(409, "POST", "/api/naming/movies/undo", o{})
	admin.want(200, "GET", "/api/naming/import", nil)
	mover, _ := a.user(admin, "mover", "full")
	for _, r := range [][2]string{{"GET", "/api/naming"}, {"POST", "/api/naming/preview"}, {"GET", "/api/naming/import"}, {"PUT", "/api/naming/movies"}, {"DELETE", "/api/naming/movies/" + short}, {"POST", "/api/naming/movies/use"}, {"GET", "/api/naming/movies/changes"}, {"POST", "/api/naming/movies/rename"}, {"POST", "/api/naming/movies/undo"}} {
		mover.want(403, r[0], r[1], o{})
	}
	admin.want(200, "DELETE", "/api/naming/movies/"+short, nil)
	if n := admin.want(200, "GET", "/api/shows/order", nil); n["order"] != "TMDB" || n["ready"] != false || n["plan"] != nil {
		t.Error(n)
	}
	admin.want(200, "PUT", "/api/shows/order", o{"order": "TMDB"})
	admin.want(409, "PUT", "/api/shows/order", o{"order": "TheTVDB"}) // there's no key for it
	admin.want(409, "PUT", "/api/shows/order", o{"order": "Other"})
	admin.want(409, "POST", "/api/shows/order/check", o{"order": "TheTVDB"})
	admin.want(409, "GET", "/api/shows/order/changes", nil)
	admin.want(409, "POST", "/api/shows/order/switch", o{"order": "TheTVDB", "acknowledged": "I Acknowledge"})
	for _, r := range [][2]string{{"GET", "/api/shows/order"}, {"PUT", "/api/shows/order"}, {"GET", "/api/shows/order/changes"}, {"POST", "/api/shows/order/check"}, {"POST", "/api/shows/order/switch"}} {
		mover.want(403, r[0], r[1], o{"order": "TMDB"})
	}
	undated := admin.want(200, "POST", "/api/movies", o{"tmdbId": 999002, "profile": "balanced"})["id"].(string)
	full, _ := a.user(admin, "helper", "full")
	if n := full.want(200, "POST", "/api/movies/"+undated+"/refresh", nil); n["changed"] != false {
		t.Error(n)
	}
	full.want(404, "POST", "/api/movies/nope/refresh", nil)
	full.want(404, "POST", "/api/shows/nope/refresh", nil)
	full.want(200, "DELETE", "/api/movies/"+id, nil)
	full.want(404, "GET", "/api/movies/"+id, nil)
}

func TestShowRoles(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	admin.want(409, "GET", "/api/lookup/shows?q=open", nil) // no TMDB key yet
	admin.want(200, "POST", "/api/integrations", o{"type": "tmdb", "values": o{"api_key": "good"}})
	if _, x := admin.do("GET", "/api/lookup/shows?q=open", nil); !strings.Contains(x, "Open Show") {
		t.Error(x)
	}
	admin.want(422, "POST", "/api/shows", o{"tmdbId": 777, "profile": "balanced", "get": "some"})
	id := admin.want(200, "POST", "/api/shows", o{"tmdbId": 777, "profile": "balanced", "get": "all"})["id"].(string)
	show := "/api/shows/" + id
	admin.want(409, "POST", "/api/shows", o{"tmdbId": 777, "profile": "balanced", "get": "all"})
	admin.want(422, "PATCH", show, o{"kind": "odd"})
	admin.want(400, "PUT", show+"/wanted", o{"wanted": false}) // no season
	admin.want(200, "PUT", show+"/wanted", o{"season": 1, "episode": 2, "wanted": false})
	admin.want(200, "PUT", show+"/wanted", o{"season": 0, "wanted": true})
	admin.want(404, "POST", show+"/search", o{"season": 9})
	admin.want(400, "POST", show+"/search", o{"episode": 9})
	admin.want(200, "GET", show+"/results?season=1&episode=0&holding=2", nil)
	admin.want(400, "GET", show+"/results?season=1&episode=0&holding=x", nil)
	admin.want(404, "POST", "/api/shows/nope/search", o{})
	admin.want(409, "POST", show+"/search", o{"season": 2, "episode": 3}) // not aired
	admin.want(422, "DELETE", "/api/profiles/balanced", nil)
	view, _ := a.user(admin, "viewer", "readonly")
	if view.want(200, "GET", show, nil)["kind"] != "standard" {
		t.Error("a viewer can't see the library")
	}
	for _, r := range [][2]string{{"POST", "/api/shows"}, {"PATCH", show}, {"DELETE", show}, {"POST", show + "/search"}, {"PUT", show + "/wanted"}, {"GET", "/api/lookup/shows?q=x"}} {
		view.want(403, r[0], r[1], o{})
	}
	full, _ := a.user(admin, "helper", "full")
	if x := full.want(200, "GET", "/api/settings/library", nil); x["shows"] != "" || x["missingShows"] == "" {
		t.Error(x)
	}
	full.want(200, "DELETE", show, nil)
	full.want(404, "GET", show, nil)
}

func TestNamesInHistory(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	sam, id := a.user(admin, "sam", "readonly")
	for _, bad := range []o{{"email": "sam"}, {"email": "Sam <sam@example.com>"}, {"email": "sam@home"}, {"email": "a@example.com\nBcc: b@example.com"}, {"name": "S\u202eam"}, {"name": strings.Repeat("x", 101)}} {
		sam.want(422, "PUT", "/api/me/details", bad)
		admin.want(422, "PATCH", "/api/users/"+id, bad)
	}
	me := sam.want(200, "PUT", "/api/me/details", o{"name": "  Sam   Example ", "email": "sam@example.com"})
	if me["name"] != "Sam Example" || me["email"] != "sam@example.com" {
		t.Error(me)
	}
	sam.want(200, "PUT", "/api/me/details", o{"name": "Sam Example", "email": "sam@example.com"}) // no change, so no event
	// Changing only the role leaves the rest alone.
	if u := admin.want(200, "PATCH", "/api/users/"+id, o{"role": "full"}); u["email"] != "sam@example.com" {
		t.Error(u)
	}
	history := func() []map[string]any {
		_, x := admin.do("GET", "/api/activity", nil)
		if strings.Contains(x, "example.com") {
			t.Error("an address is in the history")
		}
		var out []map[string]any
		if err := json.Unmarshal([]byte(x), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	h := history()
	if h[0]["subjectName"] != "Sam Example" || h[1]["action"] != "user.details_changed" || h[1]["actor"] != "sam" || h[1]["actorName"] != "Sam Example" || h[2]["action"] == "user.details_changed" {
		t.Error(h[:3])
	}
	// Sign-ins from before the name was known show it too.
	for _, e := range h {
		if e["actor"] == "sam" && e["actorName"] != "Sam Example" {
			t.Error(e)
		}
	}
	// Removing someone keeps their name, and a new person with the username doesn't inherit it.
	admin.want(200, "DELETE", "/api/users/"+id, nil)
	admin.want(200, "POST", "/api/users", o{"username": "sam", "password": pw, "role": "limited", "name": "Samira"})
	h = history()
	if h[0]["subjectName"] != "Samira" || h[1]["action"] != "user.deleted" || h[1]["subjectName"] != "Sam Example" {
		t.Error(h[:2])
	}
	if _, x := admin.do("GET", "/api/users", nil); !strings.Contains(x, "Samira") {
		t.Error(x)
	}
}

func TestPreviewsAndFixes(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	admin.want(200, "POST", "/api/integrations", o{"type": "tmdb", "values": o{"api_key": "good"}})
	id := admin.want(200, "POST", "/api/movies", o{"tmdbId": 10378, "profile": "balanced"})["id"].(string)
	admin.want(409, "GET", "/api/movies/"+id+"/preview", nil) // no file yet
	admin.want(409, "POST", "/api/movies/"+id+"/preview", o{"at": 5})
	admin.want(409, "POST", "/api/movies/"+id+"/fix", o{"wrong": true})
	admin.want(400, "POST", "/api/movies/"+id+"/preview", o{"path": "/etc/passwd"})
	admin.want(400, "GET", "/api/shows/x/preview", nil)
	admin.want(400, "GET", "/api/shows/x/preview?season=1&episode=0", nil)
	admin.want(400, "POST", "/api/shows/x/fix", o{"season": 1})
	admin.want(422, "PUT", "/api/files/settings", o{"check": true, "days": 0})
	admin.want(200, "PUT", "/api/files/settings", o{"check": true, "days": 7, "repair": false})
	if s := admin.want(200, "GET", "/api/files", nil)["settings"].(o); s["days"] != 7.0 || s["repair"] != false {
		t.Error("settings not saved", s)
	}

	dir := filepath.Join(t.TempDir(), "preview")
	a.s.Library.Clips = preview.New(dir)
	if err := errors.Join(os.MkdirAll(dir, 0o700), os.WriteFile(filepath.Join(dir, "ABC234.mp4"), []byte("0123456789"), 0o600)); err != nil {
		t.Fatal(err)
	}
	if code, text := admin.do("GET", "/api/clips/ABC234", nil, "Range", "bytes=2-4"); code != 206 || text != "234" {
		t.Error("a browser needs parts of a clip:", code, text)
	}
	admin.want(404, "GET", "/api/clips/ZZZ", nil)
	admin.want(404, "GET", "/api/clips/..%2f..%2ft.db", nil)
}

// Someone who has just made the first account is taken through the rest. An install from before the wizard isn't.
func TestWizardProgress(t *testing.T) {
	a := newApp(t)
	b := a.admin()
	if p := b.want(200, "GET", "/api/wizard", nil); p["step"] != "debrid" || p["done"] != false {
		t.Errorf("after the first account: %v", p)
	}
	b.want(200, "PUT", "/api/wizard", o{"step": "servers", "done": false})
	if p := b.want(200, "GET", "/api/wizard", nil); p["step"] != "servers" {
		t.Errorf("not saved: %v", p)
	}
	if code, _ := b.do("PUT", "/api/wizard", o{"step": "<b>", "done": true}); code < 400 {
		t.Errorf("a step that can't exist was saved: %d", code)
	}
}
