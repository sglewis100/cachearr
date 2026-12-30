package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"cachearr/internal/auth"
)

// The MCP server, so AI apps can use Cachearr with the same API keys. Every message stands on its own:
// there are no sessions, and each tool only makes calls that its key could make itself.
// It follows revision 2026-07-28, and still answers apps that begin with "initialize" as earlier ones did.

const newest = "2026-07-28"

var earlier = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

const (
	codeParse    = -32700
	codeInvalid  = -32600
	codeMethod   = -32601
	codeParams   = -32602
	codeInternal = -32603
	codeHeaders  = -32020
	codeVersion  = -32022

	metaVersion = "io.modelcontextprotocol/protocolVersion"
	metaCan     = "io.modelcontextprotocol/clientCapabilities"
	metaServer  = "io.modelcontextprotocol/serverInfo"
)

const manual = "Cachearr finds movies and TV shows that are already cached on debrid services and keeps a media library of them. " +
	"Titles have an id of their own once they're in the library, and a tmdb_id before that. Use search_library first, and find_title only for something that isn't there. " +
	"Searches run in the background: start one, then look at the title again a little later. When the person wants to choose a release, use interactive_search, show what it finds, then interactive_open and interactive_use. Ask the person before you remove, add or approve something they didn't clearly ask for."

type rpc struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`

	status int
}

func (e *rpcError) Error() string { return e.Message }

type rpcParams struct {
	Meta      map[string]json.RawMessage `json:"_meta"`
	Name      string                     `json:"name"`
	Arguments json.RawMessage            `json:"arguments"`
	Version   string                     `json:"protocolVersion"`
}

func answer(w http.ResponseWriter, code int, id json.RawMessage, result any, err *rpcError) {
	out := map[string]any{"jsonrpc": "2.0"}
	if len(id) > 0 {
		out["id"] = id
	}
	if err != nil {
		out["error"] = err
	} else {
		out["result"] = result
	}
	reply(w, code, out)
}

// mcp answers one message. Calls go to the API itself, so they're allowed or refused there.
func (s *Server) mcp(inner http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, hr *http.Request) {
		now, err := s.reach(hr.Context())
		if err == nil {
			err = s.mayReach(hr, now.MCP, "Cachearr's MCP server")
		}
		if err != nil {
			s.fail(w, &request{Request: hr}, err)
			return
		}
		hr = hr.WithContext(byMCP(hr.Context()))
		if hr.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			reply(w, http.StatusMethodNotAllowed, problem{Error: "This is Cachearr's MCP server. Add this address to an app that supports MCP, with an API key from My Profile."})
			return
		}
		r := &request{Request: hr}
		u, err := (*auth.User)(nil), error(auth.ErrKey)
		if keyOf(hr) != "" {
			u, err = s.who(r)
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		var m rpc
		body, err := io.ReadAll(http.MaxBytesReader(w, hr.Body, 1<<20))
		if err != nil || !json.Valid(body) {
			answer(w, http.StatusBadRequest, nil, nil, &rpcError{Code: codeParse, Message: "The message isn't valid JSON."})
			return
		}
		if json.Unmarshal(body, &m) != nil || m.Version != "2.0" {
			answer(w, http.StatusBadRequest, nil, nil, &rpcError{Code: codeInvalid, Message: "Send one JSON-RPC 2.0 message at a time."})
			return
		}
		if len(m.ID) == 0 || m.Method == "" { // a notification or an answer, and nothing here waits for either
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if string(m.ID) == "null" || m.ID[0] == '{' || m.ID[0] == '[' {
			answer(w, http.StatusBadRequest, nil, nil, &rpcError{Code: codeInvalid, Message: "The id must be text or a number."})
			return
		}
		var p rpcParams
		if len(m.Params) > 0 && json.Unmarshal(m.Params, &p) != nil {
			answer(w, http.StatusBadRequest, m.ID, nil, &rpcError{Code: codeParams, Message: "The params couldn't be read."})
			return
		}
		modern, bad := era(hr, &m, &p)
		if bad != nil {
			answer(w, bad.status, m.ID, nil, bad)
			return
		}
		result, bad := s.mcpAnswer(&caller{s: s, r: hr, u: u, write: r.write, inner: inner}, &m, &p, modern)
		if bad != nil {
			status := http.StatusOK
			if modern && bad.status != 0 {
				status = bad.status
			}
			answer(w, status, m.ID, nil, bad)
			return
		}
		if modern {
			result["resultType"] = "complete"
			result["_meta"] = map[string]any{metaServer: s.mcpInfo()}
		}
		answer(w, http.StatusOK, m.ID, result, nil)
	}
}

func (s *Server) mcpInfo() map[string]string {
	return map[string]string{"name": "cachearr", "title": "Cachearr", "version": s.Version}
}

// era tells whether a message follows the newest revision, and if so, whether it's complete.
func era(hr *http.Request, m *rpc, p *rpcParams) (bool, *rpcError) {
	head := hr.Header.Get("MCP-Protocol-Version")
	raw, has := p.Meta[metaVersion]
	unknown := func(v string) *rpcError {
		return &rpcError{codeVersion, "Unsupported protocol version", map[string]any{"supported": append([]string{newest}, earlier...), "requested": v}, http.StatusBadRequest}
	}
	if m.Method == "initialize" {
		return false, nil
	}
	if !has && m.Method != "server/discover" && head != newest {
		if head != "" && !slices.Contains(earlier, head) {
			return false, unknown(head)
		}
		return false, nil
	}
	var v string
	if !has || json.Unmarshal(raw, &v) != nil {
		return true, &rpcError{codeParams, "_meta must have " + metaVersion + ".", nil, http.StatusBadRequest}
	}
	wrong := func(name, got, want string) *rpcError {
		return &rpcError{codeHeaders, fmt.Sprintf("Header mismatch: %s is %q but the message has %q", name, got, want), nil, http.StatusBadRequest}
	}
	if head != v {
		return true, wrong("MCP-Protocol-Version", head, v)
	}
	if v != newest {
		return true, unknown(v)
	}
	var can map[string]any
	if json.Unmarshal(p.Meta[metaCan], &can) != nil || can == nil {
		return true, &rpcError{codeParams, "_meta must have " + metaCan + ".", nil, http.StatusBadRequest}
	}
	if got := hr.Header.Get("Mcp-Method"); got != m.Method {
		return true, wrong("Mcp-Method", got, m.Method)
	}
	if got := decoded(hr.Header.Get("Mcp-Name")); m.Method == "tools/call" && got != p.Name {
		return true, wrong("Mcp-Name", got, p.Name)
	}
	return true, nil
}

// decoded reads a header that was encoded because it isn't plain text.
func decoded(v string) string {
	if x, ok := strings.CutPrefix(v, "=?base64?"); ok {
		if x, ok := strings.CutSuffix(x, "?="); ok {
			if b, err := base64.StdEncoding.DecodeString(x); err == nil {
				return string(b)
			}
		}
	}
	return v
}

func (s *Server) mcpAnswer(c *caller, m *rpc, p *rpcParams, modern bool) (map[string]any, *rpcError) {
	can := map[string]any{"tools": map[string]any{}}
	switch {
	case m.Method == "server/discover":
		return map[string]any{"supportedVersions": append([]string{newest}, earlier...), "capabilities": can, "instructions": manual, "ttlMs": 3600_000, "cacheScope": "private"}, nil
	case m.Method == "initialize":
		v := p.Version
		if !slices.Contains(earlier, v) {
			v = earlier[0]
		}
		return map[string]any{"protocolVersion": v, "capabilities": can, "serverInfo": s.mcpInfo(), "instructions": manual}, nil
	case m.Method == "ping" && !modern:
		return map[string]any{}, nil
	case m.Method == "tools/list":
		list := []any{}
		for _, t := range s.toolsFor(c.u, c.write) {
			list = append(list, t.describe())
		}
		out := map[string]any{"tools": list}
		if modern { // a key's owner may get another role
			out["ttlMs"], out["cacheScope"] = 300_000, "private"
		}
		return out, nil
	case m.Method == "tools/call":
		for _, t := range s.toolsFor(c.u, c.write) {
			if t.name == p.Name {
				return s.use(c, t, p.Arguments)
			}
		}
		for _, t := range tools {
			if t.name == p.Name {
				return toolSays("This key isn't allowed to use "+t.name+". It needs a key that can make changes, from someone whose role allows it.", true), nil
			}
		}
		return nil, &rpcError{Code: codeParams, Message: "Unknown tool: " + p.Name}
	}
	return nil, &rpcError{codeMethod, "Method not found: " + m.Method, nil, http.StatusNotFound}
}

func toolSays(text string, failed bool) map[string]any {
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": failed}
}

func (s *Server) use(c *caller, t *tool, raw json.RawMessage) (map[string]any, *rpcError) {
	args, why := t.read(raw)
	if why != "" {
		return toolSays(why, true), nil
	}
	v, err := t.do(c, args)
	var no *refusal
	if errors.As(err, &no) {
		return toolSays(no.text, true), nil
	}
	if err != nil {
		s.Log.Error("an MCP tool failed", "tool", t.name, "error", err)
		return nil, &rpcError{Code: codeInternal, Message: "Something went wrong in Cachearr. Its log has the details."}
	}
	if text, ok := v.(string); ok {
		return toolSays(text, false), nil
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, &rpcError{Code: codeInternal, Message: "The answer couldn't be written."}
	}
	return toolSays(strings.TrimSpace(b.String()), false), nil
}

// caller makes calls to the API with the key a message came with.
type caller struct {
	s     *Server
	r     *http.Request
	u     *auth.User
	write bool
	inner http.Handler
}

// refusal is the API saying no, worded for whoever asked.
type refusal struct{ text string }

func (e *refusal) Error() string { return e.text }

type captured struct {
	head http.Header
	code int
	body bytes.Buffer
}

func (c *captured) Header() http.Header { return c.head }
func (c *captured) WriteHeader(n int) {
	if c.code == 0 {
		c.code = n
	}
}
func (c *captured) Write(b []byte) (int, error) { c.WriteHeader(http.StatusOK); return c.body.Write(b) }

func (c *caller) call(ctx context.Context, method, path string, body, into any) error {
	var in io.Reader = http.NoBody
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		in = bytes.NewReader(b)
	}
	r, err := http.NewRequestWithContext(byMCP(ctx), method, path, in)
	if err != nil {
		return &refusal{"That id can't be right."}
	}
	r.RemoteAddr = c.r.RemoteAddr
	for _, h := range []string{"Authorization", "X-Api-Key", "X-Forwarded-For"} {
		r.Header[h] = c.r.Header.Values(h)
	}
	w := &captured{head: http.Header{}}
	c.inner.ServeHTTP(w, r)
	if w.code >= 400 {
		var p problem
		if json.Unmarshal(w.body.Bytes(), &p) != nil || p.Error == "" {
			p.Error = "Cachearr refused that."
		}
		if w.code >= 500 {
			return fmt.Errorf("%s %s: %s", method, path, p.Error)
		}
		for _, f := range p.Fields {
			if !strings.Contains(p.Error, f) {
				p.Error += " " + f
			}
		}
		return &refusal{p.Error}
	}
	if w.code >= 300 { // a path that isn't one, such as an id with dots in it
		return &refusal{"That id can't be right."}
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(w.body.Bytes(), into)
}
