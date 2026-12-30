package adapter

import "context"

// Tracker is a site or an app where someone keeps what they watched. Everyone connects their own, so it's
// not among the services an admin sets up.
const Tracker Kind = "tracker"

// Seen is something someone finished, by TMDB's numbers.
type Seen struct {
	Episode        bool
	TMDB           int // the movie's or the show's
	Season, Number int
	At             int64 // 0 if nobody knows
	Again          bool  // an earlier try may have worked after all
}

// Unlisted is what a tracker answers about something it doesn't have. Everything else is worth another try.
type Unlisted struct{ Message string }

func (u *Unlisted) Error() string { return u.Message }

type TrackerService interface {
	Service
	// Account says whose it is, as in a username.
	Account(ctx context.Context) (string, error)
	// Send marks these as watched and answers for each. An error of its own is about all that have no answer.
	Send(ctx context.Context, list []Seen) ([]error, error)
	// Renewed returns values to save instead of the ones it was opened with, or nil.
	Renewed() Values
}
