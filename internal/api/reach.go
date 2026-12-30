package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"sync"

	"cachearr/internal/auth"
	"cachearr/internal/events"
)

// Where API keys work from is chosen for the API and the MCP server apart. Pages in a browser use a
// session, not a key, so neither choice locks anyone out.

const (
	everywhere = "everywhere"
	lanOnly    = "lan"
	turnedOff  = "off"
)

type reach struct {
	API string `json:"api"`
	MCP string `json:"mcp"`
}

type reachKept struct {
	mu   sync.Mutex
	read bool
	now  reach
}

// notAllowed is a refusal because of where a request came from, whatever its key.
type notAllowed struct{ text string }

func (e *notAllowed) Error() string { return e.text }

func (s *Server) reach(ctx context.Context) (reach, error) {
	s.reaches.mu.Lock()
	defer s.reaches.mu.Unlock()
	if s.reaches.read {
		return s.reaches.now, nil
	}
	now := reach{API: lanOnly, MCP: turnedOff}
	var v string
	err := s.DB.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='reach'").Scan(&v)
	if err == nil {
		err = json.Unmarshal([]byte(v), &now)
	} else if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	if err != nil {
		return reach{}, err
	}
	s.reaches.now, s.reaches.read = now, true
	return now, nil
}

// tailscale is its IPv6 range, which looks like a home network's. Its IPv4 range doesn't.
var tailscale = netip.MustParsePrefix("fd7a:115c:a1e0::/48")

// passedOn are headers that only a proxy adds.
var passedOn = []string{"X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-Ip", "Forwarded", "Via", "Cf-Connecting-Ip"}

// onLAN reports whether a request comes from the local network. One that a proxy passed on has the proxy's
// own local address, so it only counts if the proxy is trusted and says who asked. If not, unknown is true.
func (s *Server) onLAN(r *http.Request) (local, unknown bool, _ error) {
	at, _ := remote(r)
	list, err := s.trusted(r.Context())
	if err != nil {
		return false, false, err
	}
	proxied := false
	for _, h := range passedOn {
		proxied = proxied || len(r.Header.Values(h)) > 0
	}
	if proxied && !s.isProxy(r.Context(), at, list) {
		return false, true, nil
	}
	if at, err = netip.ParseAddr(s.visitor(r)); err != nil {
		return false, false, nil
	}
	if s.isProxy(r.Context(), at, list) { // it didn't say who asked
		return false, true, nil
	}
	if proxied && at.Is4() && at.IsPrivate() && at.As4()[3] == 1 {
		// Docker or a router put its own address there, as Docker does for visitors over IPv6.
		return false, true, nil
	}
	return (at.IsPrivate() || at.IsLoopback() || at.IsLinkLocalUnicast()) && !tailscale.Contains(at), false, nil
}

// mayReach says why a request isn't let in, going by where it came from.
func (s *Server) mayReach(r *http.Request, choice, what string) error {
	switch choice {
	case everywhere:
		return nil
	case lanOnly:
		local, unknown, err := s.onLAN(r)
		switch {
		case err != nil || local:
			return err
		case unknown:
			return &notAllowed{what + " only answers on the local network, and a proxy keeps Cachearr from seeing where this came from. An admin can name the proxy in Settings, Users, Reverse Proxy."}
		}
		return &notAllowed{what + " only answers on the local network."}
	}
	return &notAllowed{what + " is turned off. An admin can turn it on in Settings, Users, API and MCP."}
}

type fromMCP struct{}

// byMCP marks a call that the MCP server makes, which its own setting has let in already.
func byMCP(ctx context.Context) context.Context { return context.WithValue(ctx, fromMCP{}, true) }

func (s *Server) keyMayReach(r *http.Request) error {
	if r.Context().Value(fromMCP{}) != nil {
		return nil
	}
	now, err := s.reach(r.Context())
	if err != nil {
		return err
	}
	return s.mayReach(r, now.API, "Cachearr's API")
}

func (s *Server) reachSettings(_ http.ResponseWriter, r *request) (any, error) {
	return s.reach(r.Context())
}

func (s *Server) saveReach(_ http.ResponseWriter, r *request) (any, error) {
	b, err := read[reach](r)
	if err != nil {
		return nil, err
	}
	words := map[string]string{everywhere: "everywhere", lanOnly: "LAN only", turnedOff: "off"}
	if words[b.API] == "" {
		return nil, auth.Invalid("api", "Choose one of the options.")
	}
	if words[b.MCP] == "" {
		return nil, auth.Invalid("mcp", "Choose one of the options.")
	}
	v, _ := json.Marshal(b)
	tx, err := s.DB.BeginTx(r.Context(), nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), "INSERT INTO settings VALUES('reach',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", string(v)); err != nil {
		return nil, err
	}
	if err := events.Add(r.Context(), tx, r.user.Username, "settings.reach_changed", "", strings.Join([]string{"API " + words[b.API], "MCP " + words[b.MCP]}, ", ")); err != nil {
		return nil, err
	}
	s.reaches.mu.Lock() // held until it's saved, so nothing reads the old choice in between and keeps it
	defer s.reaches.mu.Unlock()
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.reaches.now, s.reaches.read = b, true
	return b, nil
}
