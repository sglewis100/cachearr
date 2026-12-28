package library

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"cachearr/internal/events"
	"cachearr/internal/integrations"
	"cachearr/internal/release"
)

const maxKeep = 1000

func checkKeep(n int) error {
	if n < 0 || n > maxKeep {
		return integrations.FieldErrors{"keep": fmt.Sprintf("Enter a number from 1 to %d.", maxKeep)}
	}
	return nil
}

func keepText(n int) string {
	switch n {
	case 0:
		return "every episode"
	case 1:
		return "only the latest episode"
	}
	return fmt.Sprintf("only the latest %d episodes", n)
}

type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// setAside marks aired episodes that are older than a show keeps, wanted or not. Specials,
// episodes kept on purpose and those nobody asked for don't use up any of the places. An empty
// id means every show.
func (s *Service) setAside(ctx context.Context, db execer, id string) error {
	_, err := db.ExecContext(ctx, `UPDATE episodes SET aside=x.old FROM (
		SELECT show_id,season,number, keep>0 AND able AND SUM(counts) OVER (PARTITION BY show_id ORDER BY able DESC,air_at DESC,season DESC,number DESC ROWS UNBOUNDED PRECEDING)-counts>=keep AS old FROM (
			SELECT *, able AND used AS counts FROM (
				SELECT e.show_id,e.season,e.number,e.air_at,s.keep, e.season>0 AND e.pinned=0 AND e.air_at<>0 AND e.air_at<=?1 AS able, e.wanted=1 OR e.link<>'' AS used
				FROM episodes e JOIN shows s ON s.id=e.show_id WHERE ?2='' AND (s.keep>0 OR EXISTS(SELECT 1 FROM episodes o WHERE o.show_id=s.id AND o.aside=1)) OR s.id=?2))) x
		WHERE episodes.show_id=x.show_id AND episodes.season=x.season AND episodes.number=x.number AND episodes.aside<>x.old`, s.Now().Unix(), id)
	return err
}

// pin gets an episode that's older than the show keeps, and leaves it out of that rule.
func (s *Service) pin(ctx context.Context, actor string, x *Show, e *Episode) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE episodes SET wanted=1, pinned=1, aside=0, next_at=0, misses=0 WHERE show_id=? AND season=? AND number=?", x.ID, e.Season, e.Number); err != nil {
		return err
	}
	if err := errors.Join(s.setAside(ctx, tx, x.ID), events.AddAbout(ctx, tx, x.ID, part(e.ref()), actor, "show.kept", x.Info.Title, wantLabel(e.Season, e.Number))); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.hub.Publish(ShowTopic)
	if e.link != "" {
		return nil
	}
	return s.SearchShow(ctx, actor, x.ID, e.Season, e.Number, "", false)
}

// unpin puts an episode back under the rule. If the show would keep it anyway, it stops being
// wanted instead.
func (s *Service) unpin(ctx context.Context, actor string, x *Show, e *Episode) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	const one = " WHERE show_id=? AND season=? AND number=?"
	if _, err := tx.ExecContext(ctx, "UPDATE episodes SET pinned=0"+one, x.ID, e.Season, e.Number); err != nil {
		return err
	}
	if err := s.setAside(ctx, tx, x.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE episodes SET wanted=0"+one+" AND aside=0", x.ID, e.Season, e.Number); err != nil {
		return err
	}
	if err := errors.Join(s.setAside(ctx, tx, x.ID), events.AddAbout(ctx, tx, x.ID, part(e.ref()), actor, "show.unkept", x.Info.Title, wantLabel(e.Season, e.Number))); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.hub.Publish(ShowTopic)
	return s.enqueueShow(ctx, showRequest{ID: x.ID, Season: anySeason}, 5) // removes its file if it's too old
}

// trim removes the links of episodes older than the show keeps. An old one stays until enough
// newer ones have files, so a late release never leaves fewer to watch. The caller holds the claim.
func (s *Service) trim(ctx context.Context, x *Show) error {
	if x.Keep == 0 {
		return nil
	}
	list, err := s.episodes(ctx, x.ID)
	if err != nil {
		return err
	}
	now := s.Now().Unix()
	var linked []*Episode
	using := map[string]int{} // one file can hold two episodes
	for _, season := range list {
		for _, e := range season.Episodes {
			if e.link == "" {
				continue
			}
			using[e.link]++
			if e.Season > 0 && !e.Pinned && e.AirAt != 0 && e.AirAt <= now {
				linked = append(linked, e)
			}
		}
	}
	slices.SortFunc(linked, func(a, b *Episode) int { return cmp.Or(cmp.Compare(b.AirAt, a.AirAt), b.ref().Compare(a.ref())) })
	var gone []release.Ref
	for n, e := range linked {
		if n < x.Keep || !e.Aside {
			continue
		}
		if using[e.link] == 1 {
			if err := unlinkEpisode(e.link); err != nil {
				s.log.Error("could not remove an old episode's link", "path", e.link, "error", err)
				continue // tried again after the next search
			}
			s.dropSubtitles(ctx, e.link)
			os.Remove(filepath.Dir(e.link)) // only succeeds if it's empty
		}
		using[e.link]--
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE episode_copies SET current=0 WHERE show_id=? AND season=? AND number=?", x.ID, e.Season, e.Number)
		if err == nil {
			_, err = tx.ExecContext(ctx, "UPDATE episodes SET link='', note='', misses=0, next_at=0 WHERE show_id=? AND season=? AND number=?", x.ID, e.Season, e.Number)
		}
		if err == nil {
			err = tx.Commit()
		}
		tx.Rollback()
		if err != nil {
			return err
		}
		gone = append(gone, e.ref())
	}
	if len(gone) == 0 {
		return nil
	}
	if err := events.AddAbout(ctx, s.db, x.ID, part(gone...), events.System, "show.trimmed", x.Info.Title, release.Label(gone)); err != nil {
		return err
	}
	s.hub.Publish(ShowTopic)
	s.tell(ctx, x.ID, x.folder)
	return nil
}
