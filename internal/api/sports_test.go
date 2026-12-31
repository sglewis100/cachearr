package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cachearr/internal/auth"
	"cachearr/internal/fake"
	"cachearr/internal/sportarr"
)

func TestSportsPermissions(t *testing.T) {
	a := newApp(t)
	a.w.Set(func(w *fake.World) {
		w.Schedule = []map[string]any{fake.SportEvent("lg-000079", "ev-1", "UFC 331 Pereira vs Ankalaev", "2026-09-12", "22:00", "", "")}
	})
	a.s.Library.Sportarr = sportarr.New(a.svc)
	a.s.Library.Sportarr.Gap = 0
	admin := a.admin()
	limited, _ := a.user(admin, "kim", "limited")
	full, _ := a.user(admin, "fay", "full")
	path := func(p string) string {
		return strings.NewReplacer("{id}", "lg-000079", "{kind}", "poster").Replace(p)
	}
	routes := a.s.sportRoutes()
	if len(routes) < 25 {
		t.Fatal(len(routes))
	}
	for _, r := range routes { // while sports are off, there's nothing but the settings
		if strings.HasPrefix(r.path, "/api/settings") {
			continue
		}
		if code, text := admin.do(r.method, path(r.path), o{}); code != 404 {
			t.Error("off:", r.method, r.path, code, text)
		}
		if code, _ := a.browser().do(r.method, path(r.path), o{}); code != 401 {
			t.Error("signed out:", r.method, r.path, code)
		}
	}
	dir := t.TempDir()
	for _, n := range []string{"movies", "shows", "sports"} {
		os.Mkdir(filepath.Join(dir, n), 0o755)
	}
	set := admin.want(200, "GET", "/api/settings/library", nil)
	delete(set, "missing")
	delete(set, "missingShows")
	delete(set, "missingSports")
	set["folder"], set["shows"], set["sports"], set["sportsOn"] = filepath.Join(dir, "movies"), filepath.Join(dir, "shows"), filepath.Join(dir, "sports"), true
	full.want(403, "PUT", "/api/settings/library", set)
	admin.want(200, "PUT", "/api/settings/library", set)
	for _, r := range routes {
		if r.need == auth.ViewLibrary {
			if code, _ := limited.do(r.method, path(r.path), nil); code == 403 {
				t.Error("limited accounts should be able to see", r.path)
			}
			continue
		}
		if code, text := limited.do(r.method, path(r.path), o{}); code != 403 {
			t.Error("limited:", r.method, r.path, code, text)
		}
		if code, _ := full.do(r.method, path(r.path), nil); (code == 403) != (r.need == auth.ManageSystem) {
			t.Error("full:", r.method, r.path, code)
		}
	}
	follow := o{"id": "lg-000079", "teams": []any{}, "begin": "last30", "length": "full", "playoffs": true}
	admin.want(200, "POST", "/api/sports/follow", follow)
	if code, text := limited.do("GET", "/api/sports", nil); code != 200 || !strings.Contains(text, `"UFC"`) {
		t.Error(code, text)
	}
	if code, text := admin.do("GET", "/api/sports/find?q=", nil); code != 200 || strings.TrimSpace(text) != "[]" {
		t.Error("nothing typed should find nothing:", code, text)
	}
}
