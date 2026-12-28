package rdtclient

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cachearr/internal/adapter"
)

type o = map[string]any

const h = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

type world struct {
	list    []o
	after   []int // the states a new torrent goes through, one for each time it's looked at
	since   time.Time
	deleted []o
	adds    int
}

func start(t *testing.T, w *world) *client {
	m := http.NewServeMux()
	signed := func(r *http.Request) bool { c, err := r.Cookie("SID"); return err == nil && c.Value == "ok" }
	m.HandleFunc("POST /Api/Authentication/Login", func(rw http.ResponseWriter, r *http.Request) {
		var b map[string]string
		json.NewDecoder(r.Body).Decode(&b)
		if b["userName"] != "sam" || b["password"] != "good" {
			rw.WriteHeader(400)
			return
		}
		http.SetCookie(rw, &http.Cookie{Name: "SID", Value: "ok", Path: "/"})
	})
	m.HandleFunc("GET /Api/Torrents", func(rw http.ResponseWriter, r *http.Request) {
		if !signed(r) {
			rw.WriteHeader(401)
			return
		}
		for _, x := range w.list {
			if x["new"] == true && len(w.after) > 0 {
				x["rdStatus"], w.after = w.after[0], w.after[1:]
			}
		}
		json.NewEncoder(rw).Encode(w.list)
	})
	m.HandleFunc("POST /Api/Torrents/UploadMagnet", func(rw http.ResponseWriter, r *http.Request) {
		var b struct {
			Magnet  string         `json:"magnetLink"`
			Torrent map[string]any `json:"torrent"`
		}
		json.NewDecoder(r.Body).Decode(&b)
		if !signed(r) || !strings.Contains(b.Magnet, h) || b.Torrent["hostDownloadAction"] != 1.0 || b.Torrent["finishedAction"] != 0.0 {
			t.Errorf("wrong request: %+v", b)
		}
		w.adds++
		w.list = append(w.list, o{"torrentId": "new", "hash": strings.ToUpper(h), "rdName": "A Film", "rdStatus": nil, "rdAdded": w.since, "new": true})
	})
	m.HandleFunc("POST /Api/Torrents/Delete/{id}", func(rw http.ResponseWriter, r *http.Request) {
		b := o{"id": r.PathValue("id")}
		json.NewDecoder(r.Body).Decode(&b)
		w.deleted = append(w.deleted, b)
		w.list = nil
	})
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	reg := adapter.NewRegistry()
	Register(reg)
	d, _ := reg.Get("rdtclient")
	svc, err := d.New(adapter.Values{"url": srv.URL, "username": "sam", "password": "good", "service": "realdebrid", "mount_path": t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	c := svc.(*client)
	c.Wait, c.Pause = 300*time.Millisecond, time.Millisecond
	return c
}

func TestAddAndFind(t *testing.T) {
	w := &world{after: []int{0, 1, 3, 4}, since: time.Now()}
	c := start(t, w)
	if h := c.Check(t.Context()); h.State != adapter.Warning || !strings.Contains(h.Message, "empty") {
		t.Errorf("%+v", h)
	}
	if err := c.Add(t.Context(), "realdebrid", h, "A Film"); err != nil || len(w.deleted) != 0 {
		t.Fatal(err, w.deleted)
	}
	if dir, err := c.Find(t.Context(), h, "", true); dir != "" || err != nil {
		t.Error("not in the mount yet:", dir, err)
	}
	os.MkdirAll(filepath.Join(c.root, "movies", "A Film"), 0o755)
	if dir, _ := c.Find(t.Context(), h, "", true); dir != filepath.Join(c.root, "movies", "A Film") {
		t.Error(dir)
	}
	os.MkdirAll(filepath.Join(c.root, "A Film"), 0o755)
	if dir, _ := c.Find(t.Context(), h, "", true); dir != filepath.Join(c.root, "A Film") {
		t.Error(dir)
	}
	if c.Add(t.Context(), "realdebrid", h, "A Film") != nil || w.adds != 1 {
		t.Error("added again")
	}
	if c.Serves("torbox") || c.Add(t.Context(), "torbox", h, "") == nil {
		t.Error("used for another service")
	}
}

func TestNotCached(t *testing.T) {
	uncached := func(err error) bool { var no *adapter.Refused; return errors.As(err, &no) && no.Uncached }
	for name, after := range map[string][]int{"downloading": {1, 3, 3, 3}, "failed": {99}, "stuck": {0}} {
		w := &world{after: after, since: time.Now()}
		c := start(t, w)
		if err := c.Add(t.Context(), "realdebrid", h, "A Film"); !uncached(err) {
			t.Error(name, err)
		}
		if len(w.deleted) != 1 || w.deleted[0]["deleteRdTorrent"] != true {
			t.Error(name, "left behind", w.deleted)
		}
	}
	// The debrid service answered with something the user already had there.
	w := &world{after: []int{3, 3}, since: time.Now().Add(-time.Hour)}
	if c := start(t, w); !uncached(c.Add(t.Context(), "realdebrid", h, "")) || len(w.deleted) != 1 || w.deleted[0]["deleteRdTorrent"] != false {
		t.Error("the user's own item:", w.deleted)
	}
	// The user is already downloading it in rdt-client.
	w = &world{list: []o{{"torrentId": "old", "hash": h, "rdStatus": 3}}}
	if c := start(t, w); !uncached(c.Add(t.Context(), "realdebrid", h, "")) || len(w.deleted) != 0 || w.adds != 0 {
		t.Error("the user's own download was touched")
	}
}

func TestSignIn(t *testing.T) {
	c := start(t, &world{})
	c.pass = "bad"
	if h := c.Check(t.Context()); h.State != adapter.Failed || !strings.Contains(h.Message, "password") {
		t.Errorf("%+v", h)
	}
	if err := c.Add(t.Context(), "realdebrid", h, ""); err == nil || !strings.Contains(err.Error(), "password") {
		t.Error(err)
	}
}

// TorBox's own mount shows new items late, so a release that isn't there yet must not count as failed.
func TestPatience(t *testing.T) {
	c := start(t, &world{})
	if c.Patience() != 0 {
		t.Error("Real-Debrid's mounts show new items at once")
	}
	c.service = "torbox"
	if c.Patience() < 30*time.Minute {
		t.Error(c.Patience())
	}
}
