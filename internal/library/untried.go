package library

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/integrations"
	"cachearr/internal/release"
	"cachearr/internal/remote"
)

// Some debrid services can't say what they have cached. The only way to find out is to add a
// release, which the mount undoes if it wasn't cached. So only the best few are tried per search.
const (
	guesses    = 3 // misses allowed in one go, beside a service that can be asked
	allGuesses = 8 // misses allowed when no service can be asked
	cachedGain = 7 // points for being cached on every service
)

// budget is how many misses are allowed in one go.
func (t *tools) budget() int {
	if len(t.debrids) == 0 {
		return allGuesses
	}
	return guesses
}

// ready reports whether a release can be tried now.
func (c *candidate) ready() bool { return c.service != nil || len(c.untried) > 0 }

// hope is a release's score, or what it would be if it turns out to be cached.
func (c *candidate) hope() int {
	if c.service == nil && len(c.untried) > 0 {
		return c.score + c.gain
	}
	return c.score
}

// rank is for choosing what to try first: an untried release has to be clearly better than one
// that's known to be cached.
func (c *candidate) rank() int {
	if c.service == nil {
		return c.hope() - betterBy
	}
	return c.score
}

// available replaces that row of the score.
func (c *candidate) available(p release.Point) {
	c.v.Points = slices.DeleteFunc(c.v.Points, func(p release.Point) bool { return p.Label == availability })
	c.v.Points = append(c.v.Points, p)
	c.score = c.v.Score()
}

func names(list []*integrations.Ready) string {
	var out []string
	for _, x := range list {
		out = append(out, x.Name)
	}
	return strings.Join(out, " or ")
}

// guess picks the service to try a release on, if it isn't known to be cached anywhere.
func (c *candidate) guess() bool {
	if c.service != nil || len(c.untried) == 0 {
		return false
	}
	c.service = c.untried[0]
	return true
}

// elsewhere makes a release that one service refused ready for the next one that can't say in advance.
func (c *candidate) elsewhere(guess bool, err error, rejected string) bool {
	var no *adapter.Refused
	if !guess || !errors.As(err, &no) || len(c.untried) < 2 {
		return false
	}
	c.service, c.untried = nil, c.untried[1:]
	c.v.Rejected, c.capped = rejected, false
	c.available(release.Point{Label: availability, Value: "Not tried on " + names(c.untried) + " yet", Got: 0, Max: cachedGain})
	return true
}

// guessed records how a guess went. It returns false if the error has nothing to do with guessing.
func (s *Service) guessed(ctx context.Context, c *candidate, err error, list []*candidate) (handled bool, _ error) {
	d := c.service
	var no *adapter.Refused
	var out *remote.Outage
	if len(c.untried) == 0 || c.untried[0].ID != d.ID { // it was cached, so what went wrong came later
		return false, err
	}
	switch {
	case errors.As(err, &no) && no.Uncached:
		if _, err := s.db.ExecContext(ctx, "INSERT INTO avoid(service,hash,until,reason) VALUES(?,?,?,?) ON CONFLICT DO UPDATE SET wanted='', until=CASE WHEN until=0 THEN 0 ELSE excluded.until END, reason=excluded.reason",
			d.Type, c.r.Hash, s.Now().Add(12*time.Hour).Unix(), notCached); err != nil {
			return true, err
		}
		c.service, c.untried = nil, c.untried[1:]
		if len(c.untried) == 0 {
			c.available(release.Point{Label: availability, Value: "Not cached", Got: uncached, Max: cachedGain})
		} else {
			c.available(release.Point{Label: availability, Value: "Not tried on " + names(c.untried) + " yet", Got: 0, Max: cachedGain})
		}
		return true, nil
	case errors.As(err, &out): // the others can still be used, so this isn't the end of the search
		c.service = nil
		for _, x := range list {
			if n := slices.IndexFunc(x.untried, func(o *integrations.Ready) bool { return o.ID == d.ID }); n >= 0 {
				x.untried = slices.Delete(slices.Clone(x.untried), n, n+1)
				if x.service == nil && len(x.untried) == 0 {
					x.available(release.Point{Label: availability, Value: "Couldn't check every service", Got: 0, Max: cachedGain})
				}
			}
		}
		return true, nil
	}
	return false, err
}

const notCached = "Not cached there."

func types(list []integrations.Ready) []string {
	var out []string
	for _, x := range list {
		out = append(out, x.Type)
	}
	return out
}
