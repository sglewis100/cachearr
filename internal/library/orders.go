package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"cachearr/internal/adapter"
)

// Other sites' lists of a show's episodes are kept, so that a search doesn't wait for them. They only help
// to tell which episode a file is: titles and numbers in the library are those of the order it follows.

type keptOrders struct {
	AskedAt int64           `json:"at"`
	Orders  []adapter.Order `json:"orders"`
}

const (
	ordersKeep    = 30 * 24 * time.Hour
	ordersRunning = 3 * 24 * time.Hour // for a show that still gets new episodes
)

func (s *Service) loadOrders(ctx context.Context, id string) map[string]keptOrders {
	out := map[string]keptOrders{}
	var data string
	err := s.db.QueryRowContext(ctx, "SELECT data FROM other_orders WHERE show_id=?", id).Scan(&data)
	if err == nil {
		err = json.Unmarshal([]byte(data), &out)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		s.log.Error("could not read the other orders of a show", "error", err)
	}
	return out
}

// mainList is where TMDB's own list is kept, for shows that don't follow it.
const mainList = "TMDB list"

// otherOrders lists them, the surest first.
func (s *Service) otherOrders(ctx context.Context, x *Show) (out []adapter.Order) {
	all := s.loadOrders(ctx, x.ID)
	if x.Order == adapter.ByTMDB {
		delete(all, mainList)
	}
	for _, k := range []string{mainList, adapter.ByTVDB, "TVmaze", adapter.ByTMDB} {
		for _, o := range all[k].Orders {
			if x.Order != adapter.ByTMDB {
				if k == x.Order && o.Aired { // the library's own
					continue
				}
				o.Episodes = slices.Clone(o.Episodes)
				for i := range o.Episodes {
					o.Episodes[i].TMDB = nil // those would be TMDB's numbers, not the library's
				}
			}
			out = append(out, o)
		}
	}
	return out
}

// saveOrders takes the place of what was known from the same sources. One that couldn't be asked is nil.
func (s *Service) saveOrders(ctx context.Context, id string, list []*adapter.Order) {
	fresh := map[string]keptOrders{}
	for _, o := range list {
		if o != nil && len(o.Episodes) > 0 {
			k := o.Source
			if k == adapter.ByTMDB {
				k = mainList
			}
			fresh[k] = keptOrders{s.Now().Unix(), []adapter.Order{*o}}
		}
	}
	s.keepOrders(ctx, id, fresh)
}

func (s *Service) keepOrders(ctx context.Context, id string, fresh map[string]keptOrders) {
	if len(fresh) == 0 {
		return
	}
	all := s.loadOrders(ctx, id)
	for k, v := range fresh {
		all[k] = v
	}
	data, _ := json.Marshal(all)
	if _, err := s.db.ExecContext(ctx, "INSERT INTO other_orders(show_id,data) SELECT id,? FROM shows WHERE id=? ON CONFLICT DO UPDATE SET data=excluded.data", string(data), id); err != nil && ctx.Err() == nil {
		s.log.Error("could not save the other orders of a show", "error", err)
	}
}

// askOrders renews the lists of TMDB and TheTVDB when they're due. Nothing waits for them to succeed.
func (s *Service) askOrders(ctx context.Context, meta adapter.MetadataSource, id string, info *adapter.Show) {
	all := s.loadOrders(ctx, id)
	now := s.Now()
	due := func(k string) bool {
		old, ok := all[k]
		keep := ordersRunning
		if adapter.Over(info.Stage) {
			keep = ordersKeep
		}
		return !ok || now.Unix()-old.AskedAt > int64(keep.Seconds())
	}
	fresh := map[string]keptOrders{}
	ask := func(k string, get func(context.Context) ([]adapter.Order, error)) {
		if !due(k) {
			return
		}
		inner, stop := context.WithTimeout(ctx, 40*time.Second)
		defer stop()
		list, err := get(inner)
		if err != nil {
			if ctx.Err() == nil {
				s.log.Warn("could not get another order of a show's episodes", "from", k, "show", info.Title, "error", err)
			}
			return
		}
		fresh[k] = keptOrders{now.Unix(), list}
	}
	ask("TMDB", func(ctx context.Context) ([]adapter.Order, error) { return meta.Orders(ctx, info.TMDB) })
	if list, err := s.conn.Ready(ctx, adapter.Numbering); err == nil {
		for _, r := range list {
			if x, ok := r.Service.(adapter.Orderer); ok {
				ask("TheTVDB", func(ctx context.Context) ([]adapter.Order, error) { return x.Orders(ctx, info.TVDB, info.IMDB) })
				break
			}
		}
	}
	s.keepOrders(ctx, id, fresh)
}

// freshOrders does that before a search, so the first one after adding a show or a service has them.
func (s *Service) freshOrders(ctx context.Context, x *Show) {
	if x.Kind != "standard" {
		return
	}
	if meta, err := s.metadata(ctx); err == nil {
		s.askOrders(ctx, meta, x.ID, &x.Info)
	}
}
