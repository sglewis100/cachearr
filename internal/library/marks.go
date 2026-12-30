package library

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/release"
)

// A media server remembers what people watched by an episode's number, not its file. So when a switch gives
// files other numbers, what everyone watched is read first, and put on the right episodes once the server
// has found the new names.

const (
	jobMarks  = "order.marks"
	marksKeep = 2 * 24 * time.Hour // how long a server may take to find the new names
)

// mark is one person's progress with a file, known by its new episodes.
type mark struct {
	Refs []release.Ref  `json:"refs"`
	Was  adapter.Viewed `json:"was"`
}

func (s *Service) keepers(ctx context.Context) (map[string]adapter.Keeper, map[string]string, error) {
	list, err := s.conn.Ready(ctx, adapter.MediaServer)
	out, names := map[string]adapter.Keeper{}, map[string]string{}
	for _, r := range list {
		if k, ok := r.Service.(adapter.Keeper); ok {
			out[r.ID], names[r.ID] = k, r.Name
		}
	}
	return out, names, err
}

// readMarks asks every media server how far people are with the files that get other numbers.
func (s *Service) readMarks(ctx context.Context, w *switching) (map[string][]mark, error) {
	var files []*switched
	for _, f := range w.files {
		if !f.stays() {
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		return nil, nil
	}
	list, names, err := s.keepers(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string][]mark{}
	for id, k := range list {
		seen, err := k.Viewed(ctx, w.x.folder, &w.x.Info)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, &later{fmt.Sprintf("%s didn't say what people have watched. %s Cachearr tries again in a few minutes.", names[id], explain(err).Error())}
		}
		by := map[string][]adapter.Viewed{} // by path
		for _, v := range seen {
			by[v.Path] = append(by[v.Path], v)
		}
		for _, f := range files {
			links := []string{f.link}
			for _, e := range f.extra {
				links = append(links, e.link)
			}
			whole := len(links) == 1
			if len(by[f.link]) == 0 { // a part, which the server only knows by the first one
				for _, o := range files {
					if slices.Equal(o.old, f.old) && len(by[o.link]) > 0 {
						links, whole = []string{o.link}, false
						break
					}
				}
			}
			people := map[string]*mark{}
			var order []string
			for _, link := range links {
				for _, v := range by[link] {
					m := people[v.User]
					if m == nil {
						people[v.User] = &mark{f.new, v}
						order = append(order, v.User)
						continue
					}
					m.Was.Watched = m.Was.Watched && v.Watched
					m.Was.Favorite = m.Was.Favorite || v.Favorite
					m.Was.Position = max(m.Was.Position, v.Position)
				}
			}
			for _, u := range order {
				if !whole {
					people[u].Was.Position = 0
				}
				out[id] = append(out[id], *people[u])
			}
		}
	}
	return out, nil
}

func (s *Service) keepMarks(ctx context.Context, tx *sql.Tx, batch, show string, marks map[string][]mark) error {
	// What's still waiting from a switch the other way is about names that are gone.
	if _, err := tx.ExecContext(ctx, "DELETE FROM numbering_marks WHERE show_id=?", show); err != nil {
		return err
	}
	for id, list := range marks {
		b, _ := json.Marshal(list)
		if _, err := tx.ExecContext(ctx, "INSERT INTO numbering_marks(batch,show_id,service_id,data,at) VALUES(?,?,?,?,?)", batch, show, id, string(b), s.Now().Unix()); err != nil {
			return err
		}
	}
	return nil
}

// giveMarks puts what people watched on the right episodes, on servers that have found the new names.
func (s *Service) giveMarks(ctx context.Context) error {
	type row struct {
		id, at             int64
		show, server, data string
		tries              int
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,at,show_id,service_id,data,tries FROM numbering_marks WHERE state='waiting' ORDER BY tries,id")
	if err != nil {
		return err
	}
	defer rows.Close()
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.at, &r.show, &r.server, &r.data, &r.tries); err != nil {
			return err
		}
		list = append(list, r)
	}
	if err := rows.Err(); err != nil || len(list) == 0 {
		return err
	}
	rows.Close()
	servers, names, err := s.keepers(ctx)
	if err != nil {
		return err
	}
	for _, r := range list {
		var marks []mark
		if err := json.Unmarshal([]byte(r.data), &marks); err != nil {
			return err
		}
		state, note := "waiting", ""
		k := servers[r.server]
		if k == nil {
			state, note = "failed", "The media server isn't connected any more."
		} else if err := s.giveTo(ctx, k, r.show, marks, r.tries); err == nil {
			state = "done"
		} else if ctx.Err() != nil {
			return ctx.Err()
		} else if note = names[r.server] + ": " + explain(err).Error(); s.Now().Unix()-r.at > int64(marksKeep.Seconds()) {
			state = "failed"
		}
		if _, err := s.db.ExecContext(ctx, "UPDATE numbering_marks SET state=?,note=?,tries=tries+1 WHERE id=?", state, note, r.id); err != nil {
			return err
		}
		s.hub.Publish(OrderTopic)
	}
	return nil
}

func (s *Service) giveTo(ctx context.Context, k adapter.Keeper, show string, marks []mark, tries int) error {
	x, err := s.show(ctx, show)
	if err != nil {
		return err
	}
	seasons, err := s.episodes(ctx, show)
	if err != nil {
		return err
	}
	links := map[release.Ref]string{}
	for _, n := range seasons {
		for _, e := range n.Episodes {
			links[e.ref()] = e.link
		}
	}
	// It goes twice around: once to set, and once to see that everything is as it should be.
	for round := range 2 {
		now, err := k.Viewed(ctx, x.folder, &x.Info)
		if err != nil {
			return err
		}
		by, known := map[string][]adapter.Viewed{}, map[string]bool{}
		for _, v := range now {
			by[v.User+"|"+v.Path] = append(by[v.User+"|"+v.Path], v)
			known[v.Path] = true
		}
		missing, wrong := 0, 0
		for _, m := range marks {
			if link := links[m.Refs[0]]; link != "" && !known[link] {
				missing++
			}
		}
		if missing > 0 {
			if tries%5 == 0 && round == 0 {
				s.tell(ctx, show, x.folder)
			}
			return errors.New("It hasn't found the new names yet.")
		}
		if round == 0 && tries == 0 {
			if err := k.Renew(ctx, x.folder, &x.Info); err != nil {
				s.log.Warn("could not renew a show's details on a media server", "show", x.Info.Title, "error", err)
			}
		}
		for _, m := range marks {
			for _, v := range by[m.Was.User+"|"+cmp.Or(links[m.Refs[0]], "-")] {
				if v.Alike(m.Was) {
					continue
				}
				if wrong++; round == 0 {
					if err := k.SetViewed(ctx, v, m.Was); err != nil {
						return err
					}
				}
			}
		}
		if wrong == 0 {
			return nil
		} else if round > 0 {
			return errors.New("It didn't take over everything yet.")
		}
	}
	return nil
}

// MarksState is how far putting back what people watched is, for the latest switch.
type MarksState struct {
	Total   int          `json:"total"` // shows, for each server
	Done    int          `json:"done"`
	Waiting []RenameNote `json:"waiting"`
	Failed  []RenameNote `json:"failed"`
}

func (s *Service) marksState(ctx context.Context) (*MarksState, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT s.title,m.state,m.note FROM numbering_marks m JOIN shows s ON s.id=m.show_id ORDER BY s.title,m.id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := &MarksState{Waiting: []RenameNote{}, Failed: []RenameNote{}}
	for rows.Next() {
		var title, state, note string
		if err := rows.Scan(&title, &state, &note); err != nil {
			return nil, err
		}
		switch m.Total++; state {
		case "done":
			m.Done++
		case "failed":
			m.Failed = append(m.Failed, RenameNote{title, note})
		default:
			m.Waiting = append(m.Waiting, RenameNote{title, cmp.Or(note, "Waiting for the media server to find the new names.")})
		}
	}
	if m.Total == 0 {
		return nil, rows.Err()
	}
	return m, rows.Err()
}
