package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"cachearr/internal/auth"
)

// key makes an API key and gives back an app that only has the key.
func (b *browser) key(name string, write bool) (text string) {
	b.a.t.Helper()
	return b.want(200, "POST", "/api/me/keys", o{"current": pw, "name": name, "write": write})["text"].(string)
}

func TestAPIKeys(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	admin.want(422, "POST", "/api/me/keys", o{"current": "nope", "name": "Phone"})
	admin.want(422, "POST", "/api/me/keys", o{"current": pw, "name": " "})
	reads, writes := admin.key("Phone", false), admin.key("Script", true)
	admin.want(422, "POST", "/api/me/keys", o{"current": pw, "name": "phone"}) // the name is taken

	app := &browser{a, &http.Client{}}
	try := func(want int, key, method, path string, body any) string {
		t.Helper()
		code, text := app.do(method, path, body, "Authorization", "Bearer "+key)
		if code != want {
			t.Errorf("%s %s: %d, want %d: %s", method, path, code, want, text)
		}
		return text
	}
	try(200, reads, "GET", "/api/movies", nil)
	if code, _ := app.do("GET", "/api/movies", nil, "X-Api-Key", reads); code != 200 {
		t.Error("the other header:", code)
	}
	if x := try(403, reads, "POST", "/api/movies", o{"tmdbId": 1, "profile": "balanced"}); !strings.Contains(x, "only read") {
		t.Error(x)
	}
	try(409, writes, "POST", "/api/movies", o{"tmdbId": 1, "profile": "balanced"}) // allowed, but there's no TMDB yet

	// Whatever isn't on the list is refused, even with an admin's key that can write.
	for _, r := range a.s.routes() {
		if r.need == public || openAt[r.method+" "+r.path] != nil {
			continue
		}
		if x := try(403, writes, r.method, strings.ReplaceAll(r.path, "{id}", "x"), o{}); !strings.Contains(x, "API keys can't") {
			t.Error(r.path, x)
		}
	}
	try(401, "cachearr_WRONG", "GET", "/api/movies", nil)

	// A key never does more than its owner, and stops with them.
	view, id := a.user(admin, "viewer", "readonly")
	theirs := view.key("Mine", true)
	try(200, theirs, "GET", "/api/movies", nil)
	try(403, theirs, "GET", "/api/files", nil)
	try(403, theirs, "DELETE", "/api/movies/x", nil)
	var list []auth.Key
	if _, x := view.do("GET", "/api/me/keys", nil); json.Unmarshal([]byte(x), &list) != nil || len(list) != 1 || list[0].UsedAt == 0 || !list[0].Write || strings.Contains(x, theirs) || !strings.HasPrefix(theirs, list[0].Start) {
		t.Errorf("%+v", list)
	}
	admin.want(404, "DELETE", "/api/me/keys/"+list[0].ID, nil) // someone else's
	admin.want(200, "PATCH", "/api/users/"+id, o{"disabled": true})
	try(401, theirs, "GET", "/api/movies", nil)
	admin.want(200, "PATCH", "/api/users/"+id, o{"disabled": false})
	try(200, theirs, "GET", "/api/movies", nil)
	admin.want(200, "PATCH", "/api/users/"+id, o{"password": "a brand new one"})
	try(401, theirs, "GET", "/api/movies", nil)

	// Wrong keys are slowed down, and working ones aren't.
	slowed := false
	for range 40 {
		code, _ := app.do("GET", "/api/movies", nil, "Authorization", "Bearer cachearr_GUESS")
		slowed = slowed || code == 429
	}
	if !slowed {
		t.Error("guessing goes on forever")
	}
	try(200, reads, "GET", "/api/movies", nil)

	var kept string
	a.db.QueryRow("SELECT group_concat(key_hash||name||start) FROM api_keys").Scan(&kept)
	if strings.Contains(kept, reads) || strings.Contains(a.log.String(), reads) {
		t.Error("a key was stored as it is")
	}
}

// What the guide says must be what the server takes.
func TestGuideIsRight(t *testing.T) {
	a := newApp(t)
	key := a.admin().key("All", true)
	app := &browser{a, &http.Client{}}
	routes := map[string]bool{}
	for _, r := range a.s.routes() {
		routes[r.method+" "+r.path] = true
	}
	sample := map[string]any{"text": "x", "number": 1, "yes/no": true, "list": []any{}}
	for _, x := range opened {
		if !routes[x.Method+" "+x.Path] {
			t.Errorf("%s %s isn't there", x.Method, x.Path)
		}
		if x.Reads != (x.Method == "GET" || x.Path == "/api/activity/search") {
			t.Errorf("%s %s: only looking must never change anything", x.Method, x.Path)
		}
		body, q := o{}, []string{}
		for _, p := range x.Body {
			body[p.Name] = sample[p.Type]
		}
		for _, p := range x.Query {
			v := fmt.Sprint(sample[p.Type])
			if p.Name == "kind" {
				v = "open"
			}
			q = append(q, p.Name+"="+v)
		}
		path := strings.NewReplacer("{id}", "nope", "{kind}", "movies", "{tmdb}", "1", "{season}", "1", "{episode}", "1").Replace(x.Path)
		if len(q) > 0 {
			path += "?" + strings.Join(q, "&")
		}
		if code, text := app.do(x.Method, path, body, "Authorization", "Bearer "+key); code == 400 || code == 403 || code >= 500 {
			t.Errorf("%s %s with what the guide says: %d %s", x.Method, path, code, text)
		}
	}
	for _, x := range tools {
		for _, c := range x.calls {
			if openAt[c] == nil {
				t.Errorf("%s uses %s, which keys can't", x.name, c)
			}
		}
	}
	const file = "../../docs/api.md"
	want := guideText()
	if os.Getenv("UPDATE") != "" {
		if err := os.WriteFile(file, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := os.ReadFile(file); string(got) != want {
		t.Error("docs/api.md is out of date. Run the tests with UPDATE=1.")
	}
}

func guideText() string {
	b := &strings.Builder{}
	b.WriteString(guideIntro)
	groups := []string{}
	for _, x := range opened {
		if !slices.Contains(groups, x.Group) {
			groups = append(groups, x.Group)
		}
	}
	for _, g := range groups {
		fmt.Fprintf(b, "\n### %s\n", g)
		for _, x := range opened {
			if x.Group != g {
				continue
			}
			fmt.Fprintf(b, "\n**`%s %s`**\\\n%s", x.Method, x.Path, x.Say)
			if !x.Reads {
				b.WriteString(" *Needs a read and write key.*")
			}
			if x.Gives != "" {
				b.WriteString(" Gives: " + strings.ToLower(x.Gives[:1]) + x.Gives[1:])
			}
			b.WriteString("\n")
			for n, list := range [][]param{x.Query, x.Body} {
				what := []string{"In the address", "In the body"}[n]
				if len(list) == 0 {
					continue
				}
				fmt.Fprintf(b, "\n| %s | Type | |\n| --- | --- | --- |\n", what)
				for _, p := range list {
					must := "Optional. "
					if p.Must {
						must = ""
					}
					fmt.Fprintf(b, "| `%s` | %s | %s%s |\n", p.Name, p.Type, must, p.Say)
				}
			}
		}
	}
	b.WriteString(guideMCP)
	for _, x := range tools {
		key := "Read only"
		if !x.reads() {
			key = "Read and write"
		}
		fmt.Fprintf(b, "| `%s` | %s | %s |\n", x.name, key, x.say)
	}
	return b.String()
}

const guideIntro = `<!-- Made from internal/api/open.go and tools.go. Change those, then run the tests with UPDATE=1. -->
# Using Cachearr From Other Apps

Cachearr has an API, for scripts and dashboards, and an MCP server, for AI apps such as Claude. Both use the same API keys. The same guide is in Cachearr itself, under **My Profile**, with only the calls your account may use.

## Make an API Key

1. Open **My Profile** and find **API Keys**.
2. Choose **Make an API key**, and name it after the app that will use it.
3. Choose what it can do:
   - **Read only** can look at things, and never changes anything.
   - **Read and write** can also add titles, start searches, approve requests and so on.
4. Copy the key. Cachearr shows it once and only keeps a fingerprint of it.

A key acts as you, and never does more than your own role allows. Whatever a key can do, it can't touch passwords, users, services, settings or backups: those need someone who signs in. If a key gets into the wrong hands, delete it on the same page, and it stops working at once.

## Where Apps Can Connect From

An admin chooses this in **Settings**, under **Users**, for the API and the MCP server apart:

| Choice | What it means |
| --- | --- |
| On (Everywhere) | Any address, as far as your router and proxy let it in. |
| On (LAN Only) | Private addresses: 192.168.x.x, 10.x.x.x, 172.16.x.x to 172.31.x.x, their IPv6 counterparts, and the server itself. |
| Off | Nobody. |

To begin with, the API is on for the LAN only and the MCP server is off. Each works without the other. An app that comes through a reverse proxy only counts as being on the LAN if [Cachearr knows the proxy](reverse-proxy.md#tell-cachearr-about-your-proxy).

## Your First Call

Send the key with every call, in a header. Put your own address and key in this example:

` + "```bash\ncurl -H \"Authorization: Bearer YOUR_KEY\" http://localhost:8484/api/wanted\n```" + `

For apps that can only send a header called ` + "`X-Api-Key`" + `, that works too. Never put a key in an address, since those end up in logs.

- Answers are JSON. Times are seconds since 1970, and days are written as 2026-12-29.
- To change something, send JSON in the body:

` + "```bash\ncurl -X POST -H \"Authorization: Bearer YOUR_KEY\" \\\n  -d '{\"tmdbId\": 10378, \"profile\": \"balanced\"}' http://localhost:8484/api/movies\n```" + `

- An error has a sentence that says what's wrong, as in ` + "`{\"error\": \"…\"}`" + `:

| Code | What it means |
| --- | --- |
| 400 | The call couldn't be read. A name may be misspelled. |
| 401 | The key is missing or doesn't work. |
| 403 | The key can only read, its owner's role doesn't allow this, keys can't be used for it, or apps may not connect from there. The answer says which. |
| 404 | There's no such movie, show or request. |
| 409 | It can't be done right now. The answer says why. |
| 422 | A value isn't right. ` + "`fields`" + ` says which. |
| 429 | Too many wrong keys. Wait as long as ` + "`Retry-After`" + ` says. |

Cachearr is still before version 1.0, so calls can change between versions.

## Behind a Reverse Proxy

If your proxy asks people to sign in before Cachearr does, as with Authelia, apps with a key can't get past it. Let ` + "`/api/`" + ` and ` + "`/mcp`" + ` through without that sign-in. Cachearr still checks the key or the session on every call. [More about reverse proxies](reverse-proxy.md)

## Every Call
`

const guideMCP = `
## The MCP Server

MCP is how AI apps use other software. With it you can ask things like "what's missing from my library?" or "add the new season of that show". The server is part of Cachearr, at ` + "`/mcp`" + `, so there's nothing to install.

In Claude Code, run this with your own address and key:

` + "```bash\nclaude mcp add --transport http cachearr http://localhost:8484/mcp --header \"Authorization: Bearer YOUR_KEY\"\n```" + `

Many other apps take a small piece of JSON instead:

` + "```json\n{\n  \"mcpServers\": {\n    \"cachearr\": {\n      \"type\": \"http\",\n      \"url\": \"http://localhost:8484/mcp\",\n      \"headers\": { \"Authorization\": \"Bearer YOUR_KEY\" }\n    }\n  }\n}\n```" + `

The app must be able to reach that address and to send a header of your own. Apps that run on someone else's servers, such as Claude on the web, can only reach Cachearr if it's open to the internet, and may accept only servers with a sign-in page, which Cachearr's doesn't have.

A read-only key is the safe way to start: the AI can answer questions and can't change a thing. With a read and write key it can do everything in the table below, so keep your app's setting to ask you first.

| Tool | Key | What it does |
| --- | --- | --- |
`
