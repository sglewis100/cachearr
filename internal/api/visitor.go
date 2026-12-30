package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"cachearr/internal/auth"
	"cachearr/internal/events"
)

// Wrong passwords and keys are counted by address. Behind a reverse proxy every visitor has the proxy's,
// unless an admin names the proxy: only then is it believed about who's asking. Anyone could claim to be
// someone else otherwise.

// proxies are the trusted ones, and where the named ones were a moment ago.
type proxies struct {
	mu    sync.Mutex
	read  bool
	list  []string
	found map[string]lookedUp
}

type lookedUp struct {
	addrs []netip.Addr
	at    time.Time
}

func (s *Server) trusted(ctx context.Context) ([]string, error) {
	s.proxies.mu.Lock()
	defer s.proxies.mu.Unlock()
	if s.proxies.read {
		return s.proxies.list, nil
	}
	var v string
	err := s.DB.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='proxies'").Scan(&v)
	if err == nil {
		err = json.Unmarshal([]byte(v), &s.proxies.list)
	} else if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	s.proxies.read = err == nil
	return s.proxies.list, err
}

// lookup finds a container's address by its name. It changes when the container is made again.
func (s *Server) lookup(ctx context.Context, name string) []netip.Addr {
	s.proxies.mu.Lock()
	old, ok := s.proxies.found[name]
	s.proxies.mu.Unlock()
	if ok && time.Since(old.at) < time.Minute {
		return old.addrs
	}
	ctx, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	list, _ := net.DefaultResolver.LookupNetIP(ctx, "ip", name)
	for n := range list {
		list[n] = list[n].Unmap()
	}
	s.proxies.mu.Lock()
	defer s.proxies.mu.Unlock()
	if s.proxies.found == nil || len(s.proxies.found) > 100 {
		s.proxies.found = map[string]lookedUp{}
	}
	s.proxies.found[name] = lookedUp{list, time.Now()}
	return list
}

func (s *Server) isProxy(ctx context.Context, a netip.Addr, list []string) bool {
	for _, x := range list {
		if p, err := netip.ParsePrefix(x); err == nil {
			if p.Contains(a) {
				return true
			}
		} else if o, err := netip.ParseAddr(x); err == nil {
			if o.Unmap() == a {
				return true
			}
		} else if slices.Contains(s.lookup(ctx, x), a) {
			return true
		}
	}
	return false
}

func remote(r *http.Request) (netip.Addr, string) {
	p, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, r.RemoteAddr
	}
	a := p.Addr().Unmap().WithZone("")
	return a, a.String()
}

// visitor is the address of whoever is asking. A proxy adds the address it was asked from at the end of a
// list, so that's read from the end, and only as far as trusted proxies wrote it.
func (s *Server) visitor(r *http.Request) string {
	at, text := remote(r)
	if len(r.Header.Values("X-Forwarded-For")) == 0 || !at.IsValid() {
		return text
	}
	list, err := s.trusted(r.Context())
	if err != nil || len(list) == 0 {
		return text
	}
	chain := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for n := len(chain) - 1; n >= 0 && s.isProxy(r.Context(), at, list); n-- {
		next, err := netip.ParseAddr(strings.TrimSpace(chain[n]))
		if err != nil {
			break
		}
		at = next.Unmap().WithZone("")
	}
	return at.String()
}

type proxyView struct {
	Proxies []string `json:"proxies"`
	Through string   `json:"through"` // where this very request came from, if that's a proxy that isn't trusted yet
	You     string   `json:"you"`     // the address Cachearr counts wrong passwords by, for this visitor
}

func (s *Server) proxySettings(_ http.ResponseWriter, r *request) (any, error) {
	list, err := s.trusted(r.Context())
	if err != nil {
		return nil, err
	}
	v := proxyView{Proxies: append([]string{}, list...), You: s.visitor(r.Request)}
	if at, text := remote(r.Request); r.Header.Get("X-Forwarded-For") != "" && at.IsValid() && !s.isProxy(r.Context(), at, list) {
		v.Through = text
	}
	return v, nil
}

var hostRE = regexp.MustCompile(`^[a-zA-Z0-9_]([a-zA-Z0-9_.-]{0,251}[a-zA-Z0-9_])?$`)

func (s *Server) saveProxies(w http.ResponseWriter, r *request) (any, error) {
	b, err := read[struct {
		Proxies []string `json:"proxies"`
	}](r)
	if err != nil {
		return nil, err
	}
	list := []string{}
	for _, x := range b.Proxies {
		x = strings.TrimSpace(x)
		if x == "" || slices.Contains(list, x) {
			continue
		}
		_, err1 := netip.ParseAddr(x)
		p, err2 := netip.ParsePrefix(x)
		if err2 == nil && p.Bits() == 0 {
			return nil, auth.Invalid("proxies", x+" means every address there is. Enter only the proxy's own.")
		}
		digits := strings.Trim(x, "0123456789.") == "" // an address with a mistake in it, not a name
		if err1 != nil && err2 != nil && (digits || !hostRE.MatchString(x)) {
			return nil, auth.Invalid("proxies", x+" isn't a container name or an address. Use something like swag, 172.20.0.5 or 172.20.0.0/16.")
		}
		list = append(list, x)
	}
	if len(list) > 20 {
		return nil, auth.Invalid("proxies", "Enter 20 at most.")
	}
	v, _ := json.Marshal(list)
	tx, err := s.DB.BeginTx(r.Context(), nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), "INSERT INTO settings VALUES('proxies',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", string(v)); err != nil {
		return nil, err
	}
	if err := events.Add(r.Context(), tx, r.user.Username, "settings.proxies_changed", "", strings.Join(list, ", ")); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.proxies.mu.Lock()
	s.proxies.list, s.proxies.read = list, true
	s.proxies.mu.Unlock()
	return s.proxySettings(w, r)
}
