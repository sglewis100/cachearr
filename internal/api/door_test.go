package api

import (
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestWhoseGuessesCount(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	a.s.nets = func(at netip.Addr) bool { return netip.MustParsePrefix("172.19.0.0/16").Contains(at) }
	try := func(what, from, want string, headers ...string) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/session", nil)
		r.RemoteAddr = from
		for n := 0; n < len(headers); n += 2 {
			r.Header.Set(headers[n], headers[n+1])
		}
		if got := a.s.guesser(r); got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	try("at home", "192.168.1.20:5000", "")
	try("from outside", "203.0.113.5:5000", "203.0.113.5")
	try("through Docker's own address", "172.19.0.1:5000", "172.19.0.1")
	try("a proxy that says nothing", "172.19.0.12:5000", "172.19.0.12")
	try("a proxy that isn't named", "172.19.0.12:5000", "172.19.0.12", "X-Forwarded-For", "192.168.1.20")
	try("on the server itself", "127.0.0.1:5000", "127.0.0.1")
	try("Tailscale", "[fd7a:115c:a1e0::5]:5000", "fd7a:115c:a1e0::5")
	admin.want(200, "PUT", "/api/settings/proxies", o{"proxies": []string{"172.19.0.12"}})
	try("at home, through the proxy", "172.19.0.12:5000", "", "X-Forwarded-For", "192.168.1.20")
	try("from outside, through the proxy", "172.19.0.12:5000", "203.0.113.5", "X-Forwarded-For", "192.168.1.20, 203.0.113.5")
}

func TestSetupNeedsItsCode(t *testing.T) {
	a := newApp(t)
	a.s.SetupCode = "WXYZ-2345"
	b := a.browser()
	for _, p := range []string{"/api/setup", "/api/setup/upload", "/api/setup/restore"} {
		b.want(422, "POST", p, o{"username": "Boss", "password": pw})
	}
	if b.want(200, "GET", "/api/status", nil)["setupRequired"] != true {
		t.Error("nobody was let in")
	}
}

func TestBackupsNeedThePassword(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	admin.want(422, "PUT", "/api/app-backups", o{"password": "a long backup password"})
	admin.want(422, "PUT", "/api/app-backups", o{"password": "a long backup password", "current": "wrong"})
	admin.want(200, "PUT", "/api/app-backups", o{"password": "a long backup password", "current": pw})
	admin.want(422, "POST", "/api/app-backups/restore", o{"password": "a long backup password"})
	file := "/api/app-backups/files/here/" + "some-file"
	admin.want(422, "POST", file, o{"current": "wrong"})
	ticket := admin.want(200, "POST", file, o{"current": pw})["ticket"].(string)
	admin.want(409, "GET", file, nil)
	admin.want(409, "GET", "/api/app-backups/files/here/another?ticket="+ticket, nil)
	if !a.s.tickets.use(ticket, admin.want(200, "GET", "/api/me", nil)["id"].(string)+"/here/some-file") {
		t.Error("it's still good for its own file")
	}
	admin.want(409, "GET", file+"?ticket="+ticket, nil)
}
