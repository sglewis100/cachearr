package api

import (
	"crypto/rand"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"
)

const (
	knownCookie = "cachearr_known"
	searchMost  = 250 * 4 // bytes; the pages allow fewer characters
)

// guesser is who a wrong password counts for: the visitor's address, or nothing for someone who is
// certainly on the local network. A program in a container beside Cachearr has a local address too, but
// it may be passing on somebody from outside without saying so.
func (s *Server) guesser(r *http.Request) string {
	who := s.visitor(r)
	local, _, err := s.onLAN(r)
	at, bad := netip.ParseAddr(who)
	if err != nil || bad != nil || !local || !at.IsLoopback() && s.beside(at) {
		return who
	}
	if at.IsLoopback() { // a proxy on the same computer looks like this
		return who
	}
	return ""
}

func (s *Server) beside(at netip.Addr) bool {
	if s.nets == nil {
		return inContainerNet(at)
	}
	return s.nets(at)
}

// inContainerNet reports whether an address is in a network that Docker made. Its network cards have
// made-up hardware addresses, which a real one never has. Some virtual machines have them as well, and
// then people at home are only treated like everyone else.
func inContainerNet(at netip.Addr) bool {
	list, err := net.Interfaces()
	if err != nil {
		return true
	}
	for _, i := range list {
		if len(i.HardwareAddr) == 0 || i.HardwareAddr[0]&2 == 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			return true
		}
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil && p.Contains(at) {
				return true
			}
		}
	}
	return false
}

// tickets let a browser download one file, once, after its owner gave the password.
type tickets struct {
	mu sync.Mutex
	m  map[string]ticket
}

type ticket struct {
	what string
	till time.Time
}

func (t *tickets) give(what string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	for k, x := range t.m {
		if now.After(x.till) {
			delete(t.m, k)
		}
	}
	if t.m == nil {
		t.m = map[string]ticket{}
	}
	id := rand.Text()
	t.m[id] = ticket{what, now.Add(time.Minute)}
	return id
}

func (t *tickets) use(id, what string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	x, ok := t.m[id]
	if !ok || x.what != what {
		return false
	}
	delete(t.m, id)
	return time.Now().Before(x.till)
}

func (s *Server) allowDownload(_ http.ResponseWriter, r *request) (any, error) {
	p, err := read[proof](r)
	if err != nil {
		return nil, err
	}
	if err := s.proven(r, p); err != nil {
		return nil, err
	}
	return map[string]string{"ticket": s.tickets.give(r.user.ID + "/" + r.PathValue("place") + "/" + r.PathValue("name"))}, nil
}
