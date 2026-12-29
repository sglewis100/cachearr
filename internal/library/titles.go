package library

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"

	"cachearr/internal/events"
	"cachearr/internal/integrations"
	"cachearr/internal/naming"
)

// retitle gives a title the name a person chose. TMDB's own stays known as another name.
func retitle(title, listed *string, aliases *[]string, chosen string) {
	own := cmp.Or(*listed, *title)
	if chosen == "" || chosen == own {
		*title, *listed = own, ""
		return
	}
	*title, *listed = chosen, own
	if !slices.Contains(*aliases, own) {
		*aliases = append(slices.Clone(*aliases), own)
	}
}

// ChooseTitle shows a movie or show under another of the names TMDB has for it, and searches for that
// first. The folder and files keep their names until someone renames them.
func (s *Service) ChooseTitle(ctx context.Context, actor, kind, id, chosen string) error {
	ctx, done, err := s.claim(ctx, id, false)
	if err != nil {
		return err
	}
	defer done()
	var info any
	var was, now string
	known := func(title, listed string, aliases []string) error {
		if chosen != title && chosen != listed && !slices.Contains(aliases, chosen) || chosen == "" {
			return integrations.FieldErrors{"title": "Choose one of the names."}
		}
		return nil
	}
	table := "movies"
	if kind == naming.Movies {
		m, err := s.get(ctx, id)
		if err != nil {
			return err
		}
		i := &m.Info
		if err := known(i.Title, i.Listed, i.Aliases); err != nil {
			return err
		}
		was = i.Title
		retitle(&i.Title, &i.Listed, &i.Aliases, chosen)
		info, now = i, i.Title
	} else {
		x, err := s.show(ctx, id)
		if err != nil {
			return err
		}
		i := &x.Info
		if err := known(i.Title, i.Listed, i.Aliases); err != nil {
			return err
		}
		was = i.Title
		retitle(&i.Title, &i.Listed, &i.Aliases, chosen)
		info, now, table = i, i.Title, "shows"
	}
	if now == was {
		return nil
	}
	data, err := json.Marshal(info)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET data=?, title=? WHERE id=?", string(data), now, id); err != nil {
		return err
	}
	if err := events.AddFor(ctx, tx, id, actor, "movie.retitled", was, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.hub.Publish(topicOf(kind))
	return nil
}
