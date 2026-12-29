package decypharr

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cachearr/internal/adapter"
)

func TestAsksAgainWhenTorBoxIsBehind(t *testing.T) {
	const early = "failed to submit torrent to debrid: failed to process torrent: torbox API error: Status: 404"
	for _, c := range []struct {
		answers []string
		asked   int
		soon    bool
	}{{[]string{early, ""}, 2, false}, {[]string{early, early, early, early}, 4, true}, {[]string{"something else"}, 1, false}} {
		asked := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `[{"error":%q}]`, c.answers[asked])
			asked++
		}))
		reg := adapter.NewRegistry()
		Register(reg)
		def, _ := reg.Get("decypharr")
		s, err := def.New(adapter.Values{"url": srv.URL, "torbox": "torbox", "mount_path": "/m"})
		if err != nil {
			t.Fatal(err)
		}
		d := s.(*client)
		d.pause = 0
		err = d.Add(t.Context(), "torbox", strings.Repeat("a", 40), "A Title")
		var no *adapter.Refused
		if asked != c.asked || (err == nil) != (c.answers[len(c.answers)-1] == "") || errors.As(err, &no) && no.Passing != c.soon {
			t.Error(c.answers, asked, err)
		}
		srv.Close()
	}
}

func TestReasonsFromDecypharr(t *testing.T) {
	for why, want := range map[string]string{
		"content verification failed: a.mkv matches no media container signature": "unpack",
		"range 0-100 is only partially covered":                                   "unpack",
		"segments missing: 12%":                                                   "no longer has all",
		"archive is encrypted":                                                    "password",
		"no valid files found":                                                    "no video",
		"":                                                                        "couldn't get this post ready",
	} {
		if err := refusal(why); !strings.Contains(err.Error(), want) {
			t.Error(why, err)
		}
	}
}
