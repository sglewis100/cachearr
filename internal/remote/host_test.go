package remote

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Prowlarr and Bazarr can be told to answer only to certain names.
func TestRefusedHostName(t *testing.T) {
	for _, body := range []string{"<h2>Bad Request - Invalid Hostname</h2>", "Bad Request: host not allowed"} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(body))
		}))
		c := New("Prowlarr", s.URL, true, nil)
		var out any
		h, bad := c.Problem(c.JSON(t.Context(), "GET", "/", nil, &out))
		s.Close()
		if !bad || h.Message != "Prowlarr doesn't accept the name in this address." || !strings.Contains(h.Fix, "add 127.0.0.1 to the allowed hosts") {
			t.Errorf("%q: %+v", body, h)
		}
	}
}
