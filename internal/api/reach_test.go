package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWhereKeysWork(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	key := admin.key("App", false)
	if v := admin.want(200, "GET", "/api/settings/reach", nil); v["api"] != "lan" || v["mcp"] != "off" {
		t.Error("to begin with:", v)
	}
	h := a.s.Handler()
	call := func(path, from string, headers ...string) (int, string) {
		method, body := "GET", ""
		if path == "/mcp" {
			method, body = "POST", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_library","arguments":{}}}`
		}
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr = from
		r.Header.Set("Authorization", "Bearer "+key)
		for n := 0; n < len(headers); n += 2 {
			r.Header.Set(headers[n], headers[n+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	try := func(what string, api, mcp int, from string, headers ...string) {
		t.Helper()
		for path, want := range map[string]int{"/api/movies": api, "/mcp": mcp} {
			code, text := call(path, from, headers...)
			if code != want || path == "/mcp" && code == 200 && !strings.Contains(text, `"isError":false`) {
				t.Errorf("%s: %s from %s %v: %d, want %d: %s", what, path, from, headers, code, want, text)
			}
		}
	}
	set := func(api, mcp string) {
		t.Helper()
		admin.want(200, "PUT", "/api/settings/reach", o{"api": api, "mcp": mcp})
	}
	const near, far = "192.168.1.20:5000", "203.0.113.5:5000"

	try("new", 200, 403, near)
	set("everywhere", "lan")
	try("the API from anywhere, MCP at home", 200, 200, near)
	try("the API from anywhere, MCP at home", 200, 403, far)
	set("off", "everywhere") // the MCP server doesn't need the API to be on
	try("only MCP", 403, 200, near)
	try("only MCP", 403, 200, far)
	set("off", "off")
	try("both off", 403, 403, near)
	admin.want(200, "GET", "/api/movies", nil) // pages still work

	set("lan", "lan")
	for _, in := range []string{"10.0.0.1:1", "10.255.255.255:1", "172.16.0.1:1", "172.31.255.255:1", "192.168.0.1:1", "127.0.0.1:1", "[::1]:1", "[fd12::5]:1", "[fe80::5%eth0]:1", "[::ffff:192.168.1.20]:1"} {
		try("local", 200, 200, in)
	}
	for _, out := range []string{"172.15.255.255:1", "172.32.0.1:1", "192.169.0.1:1", "11.0.0.1:1", "100.64.0.1:1", "[2001:db8::5]:1", "[::ffff:203.0.113.5]:1", "nonsense"} {
		try("not local", 403, 403, out)
	}

	// A proxy has a local address, whoever it speaks for.
	const swag = "172.20.0.5:5000"
	for _, x := range [][]string{{"X-Forwarded-For", "203.0.113.5"}, {"X-Forwarded-For", "192.168.1.20"}, {"X-Real-IP", "203.0.113.5"}, {"X-Forwarded-Proto", "https"}, {"Forwarded", "for=203.0.113.5"}, {"CF-Connecting-IP", "203.0.113.5"}} {
		try("an unknown proxy", 403, 403, swag, x...)
	}
	if _, text := call("/api/movies", swag, "X-Forwarded-For", "192.168.1.20"); !strings.Contains(text, "Reverse Proxy") {
		t.Error("it should say what to do:", text)
	}
	admin.want(200, "PUT", "/api/settings/proxies", o{"proxies": []string{"172.20.0.5"}})
	try("at home, through the proxy", 200, 200, swag, "X-Forwarded-For", "192.168.1.20")
	try("from outside, through the proxy", 403, 403, swag, "X-Forwarded-For", "203.0.113.5")
	try("from outside, claiming to be at home", 403, 403, swag, "X-Forwarded-For", "192.168.1.20, 203.0.113.5")
	try("Docker hides who it is", 403, 403, swag, "X-Forwarded-For", "172.20.0.1")
	try("a script on the server itself", 200, 200, "172.20.0.1:5000")
	try("the proxy doesn't say who", 403, 403, swag)
	try("the proxy doesn't say who", 403, 403, swag, "X-Forwarded-For", "unknown")
	try("straight from outside, claiming to be at home", 403, 403, far, "X-Forwarded-For", "192.168.1.20")

	// Where it comes from is checked first, so nobody outside learns whether a key works.
	_, good := call("/api/movies", far)
	kept := key
	key = "cachearr_NOSUCHKEY"
	if _, bad := call("/api/movies", far); bad != good {
		t.Error(bad, good)
	}
	key = "something-from-a-proxy" // not one of ours, so the sign-in page still shows
	if code, _ := call("/api/me", far); code != 401 {
		t.Error(code)
	}
	key = kept

	admin.want(422, "PUT", "/api/settings/reach", o{"api": "lan", "mcp": "sometimes"})
	admin.want(422, "PUT", "/api/settings/reach", o{"api": "", "mcp": "off"})
	if v := admin.want(200, "GET", "/api/settings/reach", nil); v["api"] != "lan" || v["mcp"] != "lan" {
		t.Error(v)
	}
	app := &browser{a, &http.Client{}}
	if code, _ := app.do("PUT", "/api/settings/reach", o{"api": "everywhere", "mcp": "everywhere"}, "Authorization", "Bearer "+admin.key("Writes", true)); code != 403 {
		t.Error("a key changed where keys work:", code)
	}
}
