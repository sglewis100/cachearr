package library

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"

	"cachearr/internal/adapter"
	"cachearr/internal/events"
	"cachearr/internal/release"
)

// The library numbers and names its episodes the way one site does: TMDB, or TheTVDB if a person chose
// that. Media servers do it by library too, so there's one order for all shows. Which episode a download
// is, is always worked out with every order that's known. TMDB still says what a show is, and its number
// there is what identifies it.

const orderKey = "order"

// Order is whose numbers the library follows.
func (s *Service) Order(ctx context.Context) (string, error) {
	v := adapter.ByTMDB
	return v, s.saved(ctx, orderKey, &v)
}

// stored is how a show's order is kept in the database.
func stored(order string) string {
	if order == adapter.ByTMDB {
		return ""
	}
	return order
}

func (s *Service) lister(ctx context.Context) (adapter.Lister, error) {
	list, err := s.conn.Ready(ctx, adapter.Numbering)
	if err != nil {
		return nil, err
	}
	for _, r := range list {
		if x, ok := r.Service.(adapter.Lister); ok {
			return x, nil
		}
	}
	return nil, &Stop{"Add TheTVDB under Services first. Your library uses its episode order."}
}

// listed asks TheTVDB for a show's episodes, or returns nothing if it doesn't have the show.
func (s *Service) listed(ctx context.Context, info *adapter.Show) ([]adapter.Episode, error) {
	x, err := s.lister(ctx)
	if err != nil {
		return nil, err
	}
	return x.Episodes(ctx, info.TVDB, info.IMDB)
}

func asOrder(list []adapter.Episode) *adapter.Order {
	o := &adapter.Order{Source: adapter.ByTMDB, Name: "Aired order", Aired: true}
	for _, e := range list {
		if e.Season > 0 {
			o.Episodes = append(o.Episodes, adapter.Numbered{Season: e.Season, Number: e.Number, Title: e.Title, Aired: e.Aired, Runtime: e.Runtime})
		}
	}
	return o
}

// tieTo says what each of TheTVDB's episodes is on TMDB.
func tieTo(info *adapter.Show, tmdb, tvdb []adapter.Episode) map[release.Ref]release.Hold {
	var ours []release.Slot
	for _, e := range tmdb {
		ours = append(ours, release.Slot{Ref: release.Ref{Season: e.Season, Number: e.Number}, Title: e.Title, Date: e.Aired, Runtime: e.Runtime, Aired: true})
	}
	var theirs []adapter.Numbered
	for _, e := range tvdb {
		theirs = append(theirs, adapter.Numbered{Season: e.Season, Number: e.Number, Title: e.Title, Aired: e.Aired, Runtime: e.Runtime})
	}
	slices.SortFunc(ours, func(a, b release.Slot) int { return a.Compare(b.Ref) })
	slices.SortFunc(theirs, func(a, b adapter.Numbered) int {
		return cmp.Or(cmp.Compare(a.Season, b.Season), cmp.Compare(a.Number, b.Number))
	})
	return release.Renumber(info, ours, theirs)
}

// renewed asks for a show's details in the order it follows. Without TheTVDB's answer, a show that follows
// it keeps the episodes it has.
func (s *Service) renewed(ctx context.Context, meta adapter.MetadataSource, x *Show) (*fetched, error) {
	f, err := s.fetchShow(ctx, meta, x.Info.TMDB, x.Order)
	if x.Order == adapter.ByTMDB {
		if f != nil {
			f.apart = x.Apart
		}
		return f, err
	}
	if err == nil && (f.info == nil || f.order == x.Order) {
		return f, nil
	}
	if err != nil {
		s.log.Warn("could not get a show's episodes from TheTVDB, so it keeps those it has", "show", x.Info.Title, "error", err)
		if f, err = s.fetchShow(ctx, meta, x.Info.TMDB, adapter.ByTMDB); err != nil || f.info == nil {
			return f, err
		}
	}
	f.list, f.order, f.apart = nil, x.Order, ""
	return f, nil
}

// OrderTopic is published when the episode order, or a switch to another, changes.
const OrderTopic = "order"

// Apart is a show that doesn't follow the library's order.
type Apart struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Year  int    `json:"year"`
	Order string `json:"order"`
	Why   string `json:"why"`
}

// Numbering is whose episode numbers the library follows, and what that depends on.
type Numbering struct {
	Order string       `json:"order"`
	Shows int          `json:"shows"`
	Ready bool         `json:"ready"` // TheTVDB is connected
	Apart []Apart      `json:"apart"`
	Plan  *SwitchPlan  `json:"plan"`  // what a switch would do, once someone asked
	Last  *RenameState `json:"last"`  // the latest switch
	Marks *MarksState  `json:"marks"` // and how far people's progress is with it
}

func (s *Service) Numbering(ctx context.Context) (*Numbering, error) {
	n := &Numbering{Apart: []Apart{}}
	var err error
	if n.Order, err = s.Order(ctx); err != nil {
		return nil, err
	}
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM shows").Scan(&n.Shows); err != nil {
		return nil, err
	}
	_, err = s.lister(ctx)
	n.Ready = err == nil
	list, err := s.showList(ctx, "WHERE numbering<>? ORDER BY title", stored(n.Order))
	if err != nil {
		return nil, err
	}
	if n.Last, err = s.lastRename(ctx, bySwitch); err != nil {
		return nil, err
	}
	if n.Last == nil || !n.Last.Running {
		for _, x := range list {
			n.Apart = append(n.Apart, Apart{x.ID, x.Info.Title, x.Info.Year, x.Order, cmp.Or(x.Apart, "It hasn't been switched yet.")})
		}
	}
	if n.Plan = s.planned(); n.Plan != nil {
		for i, x := range n.Plan.Shows {
			y := *x
			y.Files = nil // there can be a thousand, and this is asked for with every bit of progress
			n.Plan.Shows[i] = &y
		}
	}
	n.Marks, err = s.marksState(ctx)
	return n, err
}

func anOrder(order string) error {
	if order != adapter.ByTMDB && order != adapter.ByTVDB {
		return &Stop{"Choose TMDB or TheTVDB."}
	}
	return nil
}

// ChooseOrder sets the order of a library that has no shows yet. One that has some is switched.
func (s *Service) ChooseOrder(ctx context.Context, actor, order string) error {
	if err := anOrder(order); err != nil {
		return err
	}
	if order == adapter.ByTVDB {
		if _, err := s.lister(ctx); err != nil {
			return &Stop{"Add TheTVDB first, with your own key."}
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var some bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM shows)").Scan(&some); err != nil {
		return err
	}
	if some {
		return &Stop{"Your library has shows already, so it has to be switched. That renames their files."}
	}
	if err := setOrder(ctx, tx, actor, order); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.hub.Publish(OrderTopic)
	return nil
}

func setOrder(ctx context.Context, tx *sql.Tx, actor, order string) error {
	return errors.Join(save(ctx, tx, orderKey, order), events.Add(ctx, tx, actor, "library.order", order, ""))
}
