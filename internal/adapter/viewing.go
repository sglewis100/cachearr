package adapter

import "context"

// Viewer is someone's account on a media server, or a profile there.
type Viewer struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Detail string `json:"detail,omitempty"` // the account a profile belongs to
}

// Watched is a movie or an episode as a media server knows it. For an episode, the numbers of the sites and
// the title are the show's.
type Watched struct {
	Episode        bool
	TMDB, TVDB     int
	IMDB           string
	Title          string
	Year           int
	Season, Number int
	Name           string // the episode's
	Length         int64  // in seconds, 0 if unknown
}

// Play is one time someone played something.
type Play struct {
	Key      string // the server's own, so it's never counted twice
	Item     string
	What     Watched
	From, At int64 // when it began, if known, and when it ended or was finished
	Start    int64 // how far in it began, in seconds
	Position int64 // how far in it ended
	Seconds  int64 // how long was really watched, or -1 if the server doesn't say
	Finished bool
	// Open means the server only says that it was played. How far is in the item's mark.
	Open   bool
	Device string
}

// Mark is how a server remembers one item for one person.
type Mark struct {
	Item     string
	What     Watched
	Watched  bool
	Count    int   // how often it was started or finished
	Position int64 // in seconds
	At       int64 // when it was last played, if known
}

// Viewings is what's new about one person on one media server.
type Viewings struct {
	Plays []Play
	Marks []Mark
	All   bool   // Marks has everything they watched, not only what may have changed
	Next  string // to be given the next time
	// Since is how far back Plays goes. What was watched before that can't be told from a mark set by hand.
	Since int64
}

// Historian is a media server that can tell what someone watched. It's only ever read.
type Historian interface {
	Service
	Viewers(ctx context.Context) ([]Viewer, error)
	// Viewings takes what the last call gave as Next, and how many watched marks are known from it.
	Viewings(ctx context.Context, viewer, next string, known int) (*Viewings, error)
}
