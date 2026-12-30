package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type aiApp struct {
	*browser
	key    string
	modern bool
}

func (x *aiApp) send(method string, params o, headers ...string) (int, o) {
	x.a.t.Helper()
	if params == nil {
		params = o{}
	}
	h := []string{"Authorization", "Bearer " + x.key, "Accept", "application/json, text/event-stream"}
	if x.modern {
		params["_meta"] = o{metaVersion: newest, metaCan: o{}}
		h = append(h, "MCP-Protocol-Version", newest, "Mcp-Method", method)
		if n, ok := params["name"].(string); ok {
			h = append(h, "Mcp-Name", n)
		}
	}
	code, text := x.do("POST", "/mcp", o{"jsonrpc": "2.0", "id": 7, "method": method, "params": params}, append(h, headers...)...)
	out := o{}
	json.Unmarshal([]byte(text), &out)
	return code, out
}

func (x *aiApp) tool(name string, args o) (string, bool) {
	x.a.t.Helper()
	code, out := x.send("tools/call", o{"name": name, "arguments": args})
	r, _ := out["result"].(o)
	if code != 200 || r == nil {
		x.a.t.Fatalf("%s: %d %v", name, code, out)
	}
	return r["content"].([]any)[0].(o)["text"].(string), r["isError"].(bool)
}

func names(out o) (list []string) {
	for _, t := range out["result"].(o)["tools"].([]any) {
		list = append(list, t.(o)["name"].(string))
	}
	return list
}

func codeOf(out o) int {
	e, _ := out["error"].(o)
	n, _ := e["code"].(float64)
	return int(n)
}

func TestMCP(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	admin.want(200, "POST", "/api/integrations", o{"type": "tmdb", "values": o{"api_key": "good"}})
	plain := &browser{a, &http.Client{}}
	reads, writes := admin.key("Reads", false), admin.key("Writes", true)

	for _, modern := range []bool{true, false} {
		ai := &aiApp{plain, writes, modern}
		if !modern {
			_, out := ai.send("initialize", o{"protocolVersion": "2025-06-18", "capabilities": o{}, "clientInfo": o{"name": "old", "version": "1"}})
			if r := out["result"].(o); r["protocolVersion"] != "2025-06-18" || r["serverInfo"].(o)["name"] != "cachearr" || r["resultType"] != nil {
				t.Error(out)
			}
			if _, out := ai.send("initialize", o{"protocolVersion": "1999-01-01"}); out["result"].(o)["protocolVersion"] != "2025-11-25" {
				t.Error(out)
			}
			if code, x := ai.do("POST", "/mcp", o{"jsonrpc": "2.0", "method": "notifications/initialized"}, "Authorization", "Bearer "+writes); code != 202 || x != "" {
				t.Error("a notification:", code, x)
			}
			if code, _ := ai.send("ping", nil, "MCP-Protocol-Version", "2025-06-18"); code != 200 {
				t.Error("ping:", code)
			}
		} else {
			_, out := ai.send("server/discover", nil)
			r := out["result"].(o)
			if r["resultType"] != "complete" || r["cacheScope"] != "private" || r["ttlMs"] == nil || r["supportedVersions"].([]any)[0] != newest || r["_meta"].(o)[metaServer] == nil {
				t.Error(out)
			}
		}
		_, out := ai.send("tools/list", nil)
		if list := names(out); len(list) != len(tools) || out["id"] != 7.0 {
			t.Error(modern, list)
		}
		if (out["result"].(o)["ttlMs"] != nil) != modern {
			t.Error("fields of the other revision", out["result"].(o)["ttlMs"])
		}
		if _, out := ai.send("tools/call", o{"name": "fly", "arguments": o{}}); codeOf(out) != codeParams {
			t.Error(out)
		}
		if code, out := ai.send("nothing/here", nil); codeOf(out) != codeMethod || (code == 404) != modern {
			t.Error(code, out)
		}
	}

	ai := &aiApp{plain, writes, true}
	x, bad := ai.tool("find_title", o{"kind": "movie", "query": "bunny"})
	if bad || !strings.Contains(x, `"tmdb_id":10378`) || strings.Contains(x, "poster") {
		t.Fatal(x)
	}
	if x, bad = ai.tool("add_title", o{"kind": "movie", "tmdb_id": 10378, "profile": "balanced"}); bad {
		t.Fatal(x)
	}
	var added struct{ ID string }
	json.Unmarshal([]byte(x), &added)
	if x, _ = ai.tool("search_library", o{"query": "big bunny"}); !strings.Contains(x, added.ID) || !strings.Contains(x, `"total":1`) {
		t.Error(x)
	}
	if x, bad = ai.tool("get_title", o{"kind": "movie", "id": added.ID}); bad || !strings.Contains(x, "Big Buck Bunny") {
		t.Error(x)
	}
	if x, bad = ai.tool("add_title", o{"kind": "show", "tmdb_id": 777, "profile": "balanced"}); bad {
		t.Fatal(x)
	}
	json.Unmarshal([]byte(x), &added)
	if x, bad = ai.tool("get_title", o{"kind": "show", "id": added.ID, "season": 1}); bad || !strings.Contains(x, `"episodes":[{`) {
		t.Error(x)
	}
	if x, bad = ai.tool("get_title", o{"kind": "show", "id": added.ID, "season": 99}); !bad {
		t.Error(x)
	}
	for _, tool := range tools { // each at least gives a proper answer to nothing, or says what it needs
		if x, bad := ai.tool(tool.name, o{}); bad != slices.ContainsFunc(tool.args, func(a arg) bool { return a.must }) {
			t.Error(tool.name, bad, x)
		}
	}
	for _, args := range []o{{"kind": "book", "id": "x"}, {"kind": "movie"}, {"kind": "movie", "id": "x", "colour": 1}, {"kind": "movie", "id": 4}, {"kind": "movie", "id": "../me"}, {"kind": "movie", "id": ".."}} {
		if x, bad := ai.tool("get_title", args); !bad {
			t.Error(args, x)
		}
	}
	if x, bad = ai.tool("remove_title", o{"kind": "show", "id": added.ID}); bad {
		t.Error(x)
	}

	limited, _ := a.user(admin, "sam", "limited")
	theirs := &aiApp{plain, limited.key("AI", true), true}
	if x, bad = theirs.tool("request_title", o{"kind": "show", "tmdb_id": 777, "get": "first"}); bad {
		t.Fatal(x)
	}
	json.Unmarshal([]byte(x), &added)
	if x, _ = ai.tool("requests", o{"status": "pending"}); !strings.Contains(x, added.ID) || !strings.Contains(x, `"asked_by":"sam"`) {
		t.Error(x)
	}
	if x, bad = theirs.tool("approve_request", o{"id": added.ID}); !bad {
		t.Error(x)
	}
	if x, bad = ai.tool("approve_request", o{"id": added.ID, "profile": "balanced"}); bad {
		t.Error(x)
	}

	// A key that only reads, and a person who may do little.
	little := &aiApp{plain, reads, true}
	_, out := little.send("tools/list", nil)
	if list := names(out); slices.Contains(list, "add_title") || slices.Contains(list, "remove_title") || !slices.Contains(list, "wanted") {
		t.Error(list)
	}
	if x, bad = little.tool("remove_title", o{"kind": "movie", "id": "x"}); !bad || !strings.Contains(x, "isn't allowed") {
		t.Error(x)
	}
	view, _ := a.user(admin, "viewer", "readonly")
	little.key = view.key("AI", true)
	_, out = little.send("tools/list", nil)
	if list := names(out); slices.Contains(list, "search_now") || slices.Contains(list, "file_health") || !slices.Contains(list, "search_library") {
		t.Error(list)
	}

	// Messages that aren't right.
	for what, h := range map[string][]string{"another method": {"Mcp-Method", "tools/call"}, "another version": {"MCP-Protocol-Version", "2025-11-25"}} {
		if code, out := ai.send("tools/list", nil, h...); code != 400 || codeOf(out) != codeHeaders {
			t.Error(what, code, out)
		}
	}
	if code, out := ai.send("tools/call", o{"name": "wanted"}, "Mcp-Name", "=?base64?d2FudGVk?="); code != 200 || out["error"] != nil {
		t.Error("an encoded name:", code, out)
	}
	ask := func(want, wantCode int, body any, h ...string) {
		t.Helper()
		code, x := plain.do("POST", "/mcp", body, append([]string{"Authorization", "Bearer " + writes}, h...)...)
		out := o{}
		json.Unmarshal([]byte(x), &out)
		if code != want || codeOf(out) != wantCode {
			t.Errorf("%d %s, want %d and %d", code, x, want, wantCode)
		}
	}
	list := o{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}
	ask(400, codeParams, list, "MCP-Protocol-Version", newest)
	ask(400, codeVersion, list, "MCP-Protocol-Version", "1900-01-01")
	ask(400, codeVersion, o{"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": o{"_meta": o{metaVersion: "2099-01-01"}}}, "MCP-Protocol-Version", "2099-01-01")
	ask(400, codeInvalid, []o{list})
	ask(400, codeInvalid, o{"id": 1, "method": "tools/list"})
	ask(403, 0, list, "Origin", "https://elsewhere.example")
	if code, _ := plain.do("GET", "/mcp", nil); code != 405 {
		t.Error("GET:", code)
	}
	if code, _ := admin.do("POST", "/mcp", list); code != 401 {
		t.Error("a session is not a key:", code)
	}
}
