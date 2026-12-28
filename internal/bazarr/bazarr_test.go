package bazarr

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"cachearr/internal/adapter"
	"cachearr/internal/arr"
)

func TestCheck(t *testing.T) {
	radarr, sonarr := "", ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sub/api/system/status" || r.URL.RawQuery != "" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("X-API-KEY") != "good" {
			w.WriteHeader(401)
			return
		}
		fmt.Fprintf(w, `{"data":{"bazarr_version":"1.6.0","sonarr_version":%q,"radarr_version":%q}}`, sonarr, radarr)
	}))
	defer s.Close()
	reg := adapter.NewRegistry()
	Register(reg)
	d, _ := reg.Get("bazarr")
	check := func(key string) adapter.Health {
		v, bad := d.Validate(adapter.Values{"url": s.URL + "/sub/", "api_key": key})
		if len(bad) > 0 {
			t.Fatal(bad)
		}
		x, _ := d.New(v)
		if !x.(adapter.SubtitleFinder).Replaces() {
			t.Error("replacing should be on at first")
		}
		return x.Check(t.Context())
	}
	if h := check("bad"); h.State != adapter.Failed {
		t.Error(h)
	}
	if h := check("good"); h.State != adapter.Warning {
		t.Error(h)
	}
	radarr, sonarr = "6.0.4.1", "4.0.16.1" // the real ones
	if h := check("good"); h.State != adapter.Warning {
		t.Error(h)
	}
	radarr = arr.Radarr
	if h := check("good"); h.State != adapter.OK || h.Details[1].Value != "Connected" || h.Details[2].Value != "Not connected" {
		t.Error(h)
	}
}
