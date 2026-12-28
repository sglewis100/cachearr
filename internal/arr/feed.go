package arr

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"cachearr/internal/library"
)

// The live feed tells Bazarr what changed, so subtitles are looked for right away and not at its
// next hourly sync. It speaks the small part of SignalR's JSON protocol that Bazarr uses.

const (
	mark = 0x1e // ends every message
	ping = `{"type":6}`
)

func (s *Server) negotiate(w http.ResponseWriter, _ *http.Request) {
	send(w, http.StatusOK, o{"negotiateVersion": 0, "connectionId": "cachearr", "availableTransports": []o{{"transport": "WebSockets", "transferFormats": []string{"Text"}}}})
}

func (s *Server) feed(app string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Access depends on the key and never on a browser's cookie, so any origin will do.
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return // it answered already
		}
		defer c.CloseNow()
		c.SetReadLimit(1 << 16)
		if err := s.talk(r.Context(), c, app, r); err != nil && r.Context().Err() == nil && websocket.CloseStatus(err) == -1 {
			s.log.Debug("Bazarr's live feed ended", "app", app, "error", err)
		}
	}
}

func (s *Server) talk(ctx context.Context, c *websocket.Conn, app string, r *http.Request) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	write := func(text string) error {
		ctx, done := context.WithTimeout(ctx, 10*time.Second)
		defer done()
		return c.Write(ctx, websocket.MessageText, append([]byte(text), mark))
	}
	hello, done := context.WithTimeout(ctx, 15*time.Second)
	_, b, err := c.Read(hello)
	done()
	if err != nil {
		return err
	}
	var h struct{ Protocol string }
	if json.Unmarshal(bytes.TrimRight(b, "\x1e"), &h) != nil || h.Protocol != "json" {
		write(`{"error":"Only JSON is supported."}`)
		return fmt.Errorf("unknown protocol")
	}
	topic := library.Topic
	if app == "sonarr" {
		topic = library.ShowTopic
	}
	changes, stop := s.hub.Subscribe()
	defer stop()
	known, err := s.snapshot(ctx, app)
	if err != nil {
		return err
	}
	if err := write(`{}`); err != nil {
		return err
	}
	gone := make(chan error, 1)
	go func() { // what it sends doesn't matter, but reading notices when it leaves
		for {
			if _, _, err := c.Read(ctx); err != nil {
				gone <- err
				return
			}
		}
	}()
	beat := time.NewTicker(10 * time.Second)
	defer beat.Stop()
	var due <-chan time.Time
	turn := 0
	for {
		select {
		case <-ctx.Done():
			c.Close(websocket.StatusGoingAway, "")
			return nil
		case err := <-gone:
			return err
		case <-beat.C:
			if ok, err := s.allowed(r); err != nil || !ok { // the key was replaced or Bazarr removed
				c.Close(websocket.StatusPolicyViolation, "")
				return err
			}
			if err := write(ping); err != nil {
				return err
			}
		case t := <-changes:
			if t == topic && due == nil {
				due = time.After(s.Pause)
			}
		case <-due:
			due = nil
			now, err := s.snapshot(ctx, app)
			if err != nil {
				return err
			}
			for _, m := range differences(app, known, now, &turn) {
				b, _ := json.Marshal(o{"type": 1, "target": "receiveMessage", "arguments": []any{m}})
				if err := write(string(b)); err != nil {
					return err
				}
			}
			known = now
		}
	}
}

// seen is a title as Bazarr last heard of it. Files names every video in it.
type seen struct {
	title, files string
	year         int
}

func (s *Server) snapshot(ctx context.Context, app string) (map[int64]seen, error) {
	out := map[int64]seen{}
	if app == "radarr" {
		list, err := s.lib.NumberedMovies(ctx, 0)
		for _, m := range list {
			out[m.ID] = seen{m.Info.Title, fmt.Sprint(m.Video.ID, m.Video.Path), m.Info.Year}
		}
		return out, err
	}
	list, err := s.lib.NumberedShows(ctx, 0)
	if err != nil {
		return nil, err
	}
	for _, x := range list {
		out[x.ID] = seen{x.Info.Title, "", x.Info.Year}
	}
	es, err := s.lib.NumberedEpisodes(ctx, 0, 0, 0)
	for _, e := range es {
		if x, ok := out[e.Show]; ok {
			x.files += fmt.Sprintln(e.ID, e.Video.ID, e.Video.Path)
			out[e.Show] = x
		}
	}
	return out, err
}

// differences words what changed the way Radarr and Sonarr do.
func differences(app string, before, now map[int64]seen, turn *int) []o {
	var out []o
	name := "movie"
	if app == "sonarr" {
		name = "series"
	}
	add := func(id int64, x seen, action string, episodes bool) {
		*turn++ // Bazarr ignores a message that's the same as the one before
		out = append(out, o{"name": name, "body": o{"action": action, "resource": o{"id": id, "title": x.title, "year": x.year, "episodesChanged": episodes, "turn": *turn}}})
	}
	for id, x := range before {
		if _, ok := now[id]; !ok {
			add(id, x, "deleted", false)
		}
	}
	for id, x := range now {
		old, ok := before[id]
		if !ok || old.title != x.title || old.year != x.year || name == "movie" && old.files != x.files {
			add(id, x, "updated", false) // a show has to be known before its episodes
		}
		if name == "series" && old.files != x.files {
			add(id, x, "updated", true)
		}
	}
	return out
}
