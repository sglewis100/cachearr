package sportarr

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func standIn(t *testing.T, total int) (*Client, *int) {
	asked := 0
	m := http.NewServeMux()
	m.HandleFunc("GET /api/public/v1/events", func(w http.ResponseWriter, r *http.Request) {
		asked++
		n, _ := strconv.Atoi(r.URL.Query().Get("page"))
		size, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
		items := []map[string]any{}
		for i := (n - 1) * size; i < min(n*size, total); i++ {
			items = append(items, map[string]any{"shortId": fmt.Sprint("e", i)})
		}
		json.NewEncoder(w).Encode(map[string]any{"items": items, "total": total})
	})
	m.HandleFunc("GET /away", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://example.com/x.png", http.StatusFound)
	})
	m.HandleFunc("GET /x.png", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("picture")) })
	s := httptest.NewServer(m)
	t.Cleanup(s.Close)
	c := New(s.URL)
	c.Gap = 0
	return c, &asked
}

func TestReadsPages(t *testing.T) {
	c, asked := standIn(t, 250)
	l, whole, err := c.Events(t.Context(), "l", "", "", "", false, 10)
	if err != nil || !whole || len(l) != 250 || *asked != 3 || l[249].ID != "e249" {
		t.Fatal(len(l), whole, *asked, err)
	}
	if l, whole, err = c.Events(t.Context(), "l", "", "", "", true, 2); err != nil || whole || len(l) != 200 {
		t.Fatal(len(l), whole, err)
	}
}

func TestStaysUnderTheLimits(t *testing.T) {
	c, asked := standIn(t, 1)
	c.Gap = 40 * time.Millisecond
	from := time.Now()
	for range 4 {
		c.Events(t.Context(), "l", "", "", "", false, 1)
	}
	if d := time.Since(from); d < 120*time.Millisecond {
		t.Error("asked too quickly", d)
	}
	c.hour = nil
	for range hourly {
		c.hour = append(c.hour, time.Now())
	}
	n := *asked
	if _, _, err := c.Events(t.Context(), "l", "", "", "", false, 1); err == nil || *asked != n {
		t.Error("asked more than allowed in an hour", err)
	}
	c.hour[0] = time.Now().Add(-61 * time.Minute)
	if _, _, err := c.Events(t.Context(), "l", "", "", "", false, 1); err != nil {
		t.Error("an hour later it should go on:", err)
	}
	c.Gap = time.Hour
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer stop()
	if _, _, err := c.Events(ctx, "l", "", "", "", false, 1); err == nil {
		t.Error("waiting should end with the request")
	}
}

func TestPicturesOnlyFromKnownSites(t *testing.T) {
	c, _ := standIn(t, 1)
	if b, err := c.Picture(t.Context(), "http://"+c.fake+"/x.png"); err != nil || string(b) != "picture" {
		t.Error(string(b), err)
	}
	for _, a := range []string{"http://" + c.fake + "/away", "http://192.168.1.1/x.png", "https://sportarr.net.example.com/x.png", "file:///etc/passwd", "http://sportarr.net/x.png"} {
		if _, err := c.Picture(t.Context(), a); err == nil {
			t.Error("read a picture from", a)
		}
	}
}

func TestScores(t *testing.T) {
	var e []Event
	if err := json.Unmarshal([]byte(`[{"homeScore":"21","awayScore":"3"},{"homeScore":5,"awayScore":0},{"homeScore":"245/6","awayScore":null},{}]`), &e); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%s %s %s %s %s %s%s", e[0].HomeGot, e[0].AwayGot, e[1].HomeGot, e[1].AwayGot, e[2].HomeGot, e[2].AwayGot, e[3].HomeGot) != "21 3 5 0 245/6 " {
		t.Errorf("%q", e)
	}
}

func TestStarts(t *testing.T) {
	for _, x := range []struct {
		start, zone string
		known       bool
	}{{"2026-12-30T01:00:00Z", "America/New_York", true}, {"2026-12-30T00:00:00Z", "", false}, {"2026-12-30T00:00:00Z", "America/New_York", true}, {"", "", false}, {"2026-12-30T18:00:00Z", "", true}} {
		if e := (Event{Start: x.start, Zone: x.zone}); e.Starts().IsZero() == x.known {
			t.Errorf("%+v", x)
		}
	}
	if !(&Event{Status: "Postponed"}).Off() || !(&Event{Status: "cancelled"}).Off() || (&Event{Status: "scheduled"}).Off() {
		t.Error("off")
	}
}
