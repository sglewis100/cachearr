package tvdb

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cachearr/internal/adapter"
)

func TestOrders(t *testing.T) {
	logins, pin, expired := 0, "", false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			var in struct{ Apikey, Pin string }
			json.NewDecoder(r.Body).Decode(&in)
			logins++
			if pin = in.Pin; in.Apikey != "good" {
				w.WriteHeader(401)
				w.Write([]byte(`{"status":"failure","message":"InvalidAPIKey","data":null}`))
				return
			}
			w.Write([]byte(`{"status":"success","data":{"token":"tok"}}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok" || expired {
			expired = false
			w.WriteHeader(401)
			w.Write([]byte(`{"status":"failure"}`))
			return
		}
		switch p := r.URL.Path; {
		case p == "/search/remoteid/tt9":
			w.Write([]byte(`{"data":[{"movie":{"id":3}},{"series":{"id":7}}]}`))
		case p == "/series/7/episodes/official/eng" && r.URL.Query().Get("page") == "0":
			w.Write([]byte(`{"data":{"episodes":[{"seasonNumber":0,"number":1,"name":"Extra"},{"seasonNumber":1,"number":1,"name":"One","aired":"2001-01-01","runtime":25}]},"links":{"next":"x"}}`))
		case p == "/series/7/episodes/official/eng":
			w.Write([]byte(`{"data":{"episodes":[{"seasonNumber":1,"number":2,"name":null,"aired":null,"runtime":null}]},"links":{"next":null}}`))
		case strings.HasPrefix(p, "/series/7/episodes/dvd"):
			w.Write([]byte(`{"data":{"episodes":[]},"links":{"next":null}}`))
		default:
			w.WriteHeader(404)
			w.Write([]byte(`{"status":"failure"}`))
		}
	}))
	defer srv.Close()
	reg := adapter.NewRegistry()
	Register(reg, srv.URL)
	open := func(key, pin string) *client {
		s, err := reg.List()[0].New(adapter.Values{"api_key": key, "pin": pin})
		if err != nil {
			t.Fatal(err)
		}
		return s.(*client)
	}
	if h := open("bad", "").Check(t.Context()); h.State != adapter.Failed || !strings.Contains(h.Fix, "PIN") {
		t.Fatal(h)
	}
	c := open("good", "123")
	if h := c.Check(t.Context()); h.State != adapter.OK || pin != "123" {
		t.Fatal(h, pin)
	}
	logins = 0
	list, err := c.Orders(t.Context(), 7, "")
	if err != nil || len(list) != 1 || !list[0].Aired || len(list[0].Episodes) != 2 || list[0].Episodes[0].Title != "One" || logins != 0 {
		t.Fatal(list, err, logins)
	}
	if list, err := c.Orders(t.Context(), 0, "tt9"); err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	if list, err := c.Orders(t.Context(), 8, ""); err != nil || list != nil {
		t.Fatal(list, err)
	}
	expired = true
	if _, err := c.Orders(t.Context(), 7, ""); err == nil {
		t.Fatal("an expired token went unnoticed")
	}
	if list, err := c.Orders(t.Context(), 7, ""); err != nil || len(list) != 1 || logins != 1 {
		t.Fatal(list, err, logins)
	}
}
