package adapter

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"time"
)

// Movie is what a metadata service knows about a movie. Dates are YYYY-MM-DD, or empty if unknown.
type Movie struct {
	TMDB     int      `json:"tmdbId"`
	IMDB     string   `json:"imdbId,omitempty"`
	Title    string   `json:"title"`
	Listed   string   `json:"listedTitle,omitempty"` // TMDB\'s own title, if a person chose another
	Original string   `json:"originalTitle,omitempty"`
	Language string   `json:"language,omitempty"` // original language, as in "en"
	Aliases  []string `json:"aliases,omitempty"`
	Year     int      `json:"year"`
	Overview string   `json:"overview,omitempty"`
	Runtime  int      `json:"runtime,omitempty"` // minutes
	Genres   []string `json:"genres,omitempty"`
	Poster   string   `json:"poster,omitempty"`
	Backdrop string   `json:"backdrop,omitempty"`
	Logo     string   `json:"logo,omitempty"` // the title as artwork
	Cinema   string   `json:"cinema,omitempty"`
	Digital  string   `json:"digital,omitempty"`
	Physical string   `json:"physical,omitempty"`

	Tagline    string      `json:"tagline,omitempty"`
	Rating     string      `json:"rating,omitempty"` // age rating, as in "PG-13"
	Score      float64     `json:"score,omitempty"`  // from users, out of 10
	Votes      int         `json:"votes,omitempty"`
	Stage      string      `json:"stage,omitempty"`  // as in "Released" or "Post Production"
	Budget     int64       `json:"budget,omitempty"` // US dollars
	Directors  []string    `json:"directors,omitempty"`
	Writers    []string    `json:"writers,omitempty"`
	Producers  []string    `json:"producers,omitempty"`
	Cast       []Person    `json:"cast,omitempty"`
	Keywords   []string    `json:"keywords,omitempty"`
	Collection *Collection `json:"collection,omitempty"`
}

type Person struct {
	Name  string `json:"name"`
	Role  string `json:"role,omitempty"`
	Photo string `json:"photo,omitempty"`
}

type Collection struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// Show is what a metadata service knows about a TV show.
type Show struct {
	TMDB      int      `json:"tmdbId"`
	TVDB      int      `json:"tvdbId,omitempty"`
	IMDB      string   `json:"imdbId,omitempty"`
	Title     string   `json:"title"`
	Listed    string   `json:"listedTitle,omitempty"` // TMDB\'s own title, if a person chose another
	Original  string   `json:"originalTitle,omitempty"`
	Romaji    string   `json:"romaji,omitempty"` // a Japanese title in Latin letters, which anime releases use
	Language  string   `json:"language,omitempty"`
	Countries []string `json:"countries,omitempty"`
	Aliases   []string `json:"aliases,omitempty"`
	Year      int      `json:"year"`
	First     string   `json:"first,omitempty"` // when it first aired
	Overview  string   `json:"overview,omitempty"`
	Tagline   string   `json:"tagline,omitempty"`
	Runtime   int      `json:"runtime,omitempty"` // of a usual episode
	Genres    []string `json:"genres,omitempty"`
	Poster    string   `json:"poster,omitempty"`
	Backdrop  string   `json:"backdrop,omitempty"`
	Logo      string   `json:"logo,omitempty"` // the title as artwork
	Rating    string   `json:"rating,omitempty"`
	Score     float64  `json:"score,omitempty"`
	Votes     int      `json:"votes,omitempty"`
	Stage     string   `json:"stage,omitempty"` // as in "Returning Series" or "Ended"
	Type      string   `json:"type,omitempty"`  // as in "Scripted" or "Talk Show"
	Networks  []string `json:"networks,omitempty"`
	Creators  []string `json:"creators,omitempty"`
	Cast      []Person `json:"cast,omitempty"`
	Keywords  []string `json:"keywords,omitempty"`

	Namesakes []Namesake `json:"namesakes,omitempty"`
	Leading   bool       `json:"leading,omitempty"` // better known than all of those
}

// Namesake is another show with the same title.
type Namesake struct {
	Year    int    `json:"year,omitempty"`
	Votes   int    `json:"votes,omitempty"`
	First   string `json:"first,omitempty"` // when it first and last aired
	Last    string `json:"last,omitempty"`
	Seasons int    `json:"seasons,omitempty"`
	Ended   bool   `json:"ended,omitempty"`
}

// UnmarshalJSON also reads what was once saved: only the year.
func (n *Namesake) UnmarshalJSON(b []byte) error {
	var year int
	if json.Unmarshal(b, &year) == nil {
		*n = Namesake{Year: year, Votes: math.MaxInt32} // so it's not taken for the lesser one
		return nil
	}
	type plain Namesake
	return json.Unmarshal(b, (*plain)(n))
}

// Over reports whether a show's stage means there will be no more of it.
func Over(stage string) bool { return stage == "Ended" || stage == "Canceled" }

type Episode struct {
	Season   int
	Number   int
	Title    string
	Overview string
	Aired    string
	Runtime  int
}

// EpisodeMore is what's looked up about an episode only when someone asks.
type EpisodeMore struct {
	IMDB      string   `json:"imdbId,omitempty"`
	Directors []string `json:"directors"`
	Writers   []string `json:"writers"`
	Guests    []Person `json:"guests"`
	Score     float64  `json:"score"` // of 10
	Votes     int      `json:"votes"`
}

// Order is another way to number a show's episodes than TMDB's own.
type Order struct {
	Source   string     `json:"source"` // who keeps it
	Name     string     `json:"name"`
	Aired    bool       `json:"aired,omitempty"` // its keeper's main order, which most releases follow
	Episodes []Numbered `json:"episodes"`
}

// Numbered is an episode in such an order. The same one of TMDB's twice in a row means it's in parts.
type Numbered struct {
	Season  int    `json:"s"`
	Number  int    `json:"n"`
	Title   string `json:"t,omitempty"`
	Aired   string `json:"d,omitempty"` // YYYY-MM-DD
	Runtime int    `json:"m,omitempty"`
	TMDB    []int  `json:"is,omitempty"` // its season and number on TMDB, if the order says so
}

// Orderer knows how another site numbers a show. It returns nothing for a show it doesn't have.
type Orderer interface {
	Service
	Orders(ctx context.Context, tvdb int, imdb string) ([]Order, error)
}

// Lister gives a show's episodes in its keeper's main order, specials included. It returns nothing for a
// show it doesn't have.
type Lister interface {
	Service
	Episodes(ctx context.Context, tvdb int, imdb string) ([]Episode, error)
}

type MetadataSource interface {
	Service
	SearchMovies(ctx context.Context, query string) ([]Movie, error)
	Movie(ctx context.Context, id int) (*Movie, error)
	// Collection and Recommended give only the basics of each movie.
	Collection(ctx context.Context, id int) ([]Movie, error)
	Recommended(ctx context.Context, id int) ([]Movie, error)
	SearchShows(ctx context.Context, query string) ([]Show, error)
	// Show returns nil if the service no longer has the show.
	Show(ctx context.Context, id int) (*Show, []Episode, error)
	// FindShow returns the number of a show that TheTVDB lists under another, or 0.
	FindShow(ctx context.Context, tvdb int) (int, error)
	// Orders returns the other orders that TMDB keeps for a show.
	Orders(ctx context.Context, id int) ([]Order, error)
	// Episode returns nil if the service doesn't have it.
	Episode(ctx context.Context, show, season, number int) (*EpisodeMore, error)
	// Namesake gives what tells a show apart from others of its name, or nil if it's gone.
	Namesake(ctx context.Context, id int) (*Namesake, error)
	RecommendedShows(ctx context.Context, id int) ([]Show, error)
	Image(ctx context.Context, size, file string) ([]byte, error)
}

// Release is one search result. Link can contain a key, so it is never stored or shown.
type Release struct {
	Title   string
	Hash    string // lower-case info hash, empty until known
	Link    string
	Indexer string
	Size    int64
	Seeders int
	Posted  int64 // when it was posted, or 0
	TMDB    int
	IMDB    int
	TVDB    int
	Usenet  bool
	Source  string // for Usenet, what tells this offer apart from others
}

type IndexerService interface {
	Service
	SearchMovie(ctx context.Context, m *Movie, usenet bool) ([]Release, error)
	// SearchTV looks for the words among TV releases.
	SearchTV(ctx context.Context, words string, usenet bool) ([]Release, error)
	// Search looks for the words as they are, among movies or TV releases.
	Search(ctx context.Context, words string, movies, usenet bool) ([]Release, error)
	// Resolve fills in the hash of a release that came without one.
	Resolve(ctx context.Context, r *Release) error
	// NZB downloads the file that describes a Usenet release. Indexers limit how often that can be done.
	NZB(ctx context.Context, r *Release) ([]byte, error)
}

// UsenetChecker is a debrid service that can look for Usenet releases in its cache. A release may be
// known there by any of the keys. It returns nil if it isn't cached.
type UsenetChecker interface {
	Service
	CachedUsenet(ctx context.Context, keys []string) (*Cached, error)
	UsesUsenet() bool // whether an admin turned it on
}

// UsenetMount is a mount that can also add cached Usenet releases.
type UsenetMount interface {
	Mounter
	ServesUsenet(service string) bool
	// AddUsenet returns the hash the service gave it.
	AddUsenet(ctx context.Context, title string, nzb []byte) (string, error)
	Daily() int // how many files may be downloaded from indexers in a day
}

// OwnUsenet is the type of the service that streams from a person's own Usenet provider.
const OwnUsenet = "usenet"

// UsenetProvider is a source of its own: nothing has to be cached there, so only trying a release tells.
type UsenetProvider interface {
	UsenetMount
	Equal() bool // whether it's as good as a cached release, or only used when there's none
}

// Patient is a mount where new items can take this long to show up, or 0 if they show up at once.
type Patient interface{ Patience() time.Duration }

type File struct {
	Name string
	Size int64
}

type Cached struct {
	Files []File
	Size  int64 // of everything in it, or 0 if that isn't known
}

// Limits are what an admin allows on one debrid service. 0 means there's no limit.
type Limits struct {
	MaxSize int64 // the largest release, in bytes
	Quota   int64 // how much may be added in 30 days, in bytes
}

// Limited is a debrid service with limits to keep to.
type Limited interface{ Limits() Limits }

// CacheChecker is a debrid service that can look in its cache without adding anything.
type CacheChecker interface {
	Service
	Cached(ctx context.Context, hashes []string) (map[string]Cached, error)
}

// Holder is a debrid service that can say for certain whether a release is still in the account.
type Holder interface {
	Service
	Holds(ctx context.Context, hash string) (bool, error)
}

// Mounter adds cached releases to a debrid account and shows them as files.
type Mounter interface {
	Service
	// Find returns the folder of a release that's already there, or "" if it isn't.
	// A thorough look is slower but can be relied on to say that something isn't there.
	Find(ctx context.Context, hash, title string, thorough bool) (string, error)
	// Add fails with Refused, marked Uncached, if the debrid service doesn't have the release.
	Add(ctx context.Context, service, hash, title string) error
	// Serves reports whether it adds to this type of debrid service.
	Serves(service string) bool
	Root() string
}

// Locator is a mount shared by several debrid services that can say which one a release comes from.
type Locator interface {
	Mounter
	// Locate returns a release's folder and the type of its service. The type is "" if that isn't known.
	Locate(ctx context.Context, hash, title string) (dir, service string, err error)
}

// Identifier can tell which release a folder in its mount belongs to.
type Identifier interface {
	Mounter
	// Identify returns a release's hash and the type of its service. Both are "" if it isn't known.
	Identify(ctx context.Context, folder string) (hash, service string, err error)
}

// Managed is a title in another app that looks after movies or shows.
type Managed struct {
	ID         int      `json:"id"`
	TMDB       int      `json:"tmdbId"`
	TVDB       int      `json:"tvdbId"`
	Title      string   `json:"title"`
	Year       int      `json:"year"`
	Monitored  bool     `json:"monitored"`
	Follow     bool     `json:"-"` // new seasons are monitored as well
	Quality    string   `json:"quality"`
	Genres     []string `json:"genres"`
	Tags       []string `json:"tags"`
	Ended      bool     `json:"ended"`
	Files      int      `json:"files"`
	Episodes   int      `json:"episodes"`
	Size       int64    `json:"size"`
	Resolution int      `json:"resolution"` // of a movie's file
	Added      int64    `json:"added"`
}

type ManagedEpisode struct {
	Season, Number     int
	Aired              string
	Monitored, HasFile bool
}

// Library is another app's list of movies or shows.
type Library interface {
	Service
	Shows() bool
	Titles(ctx context.Context) ([]Managed, error)
	Episodes(ctx context.Context, id int) ([]ManagedEpisode, error)
}

// Namer is a manager that names files by patterns.
type Namer interface {
	Service
	Shows() bool
	Naming(ctx context.Context) (*ManagedNames, error)
}

// ManagedNames are patterns as Sonarr and Radarr write them.
type ManagedNames struct {
	Folder, Season, File string
	Repeat               bool // S01E01E02, not S01E01-E02
	Colon                string
}

// SubtitleFinder is an app that puts subtitles beside the videos it reads about in Cachearr.
type SubtitleFinder interface {
	Service
	Replaces() bool // whether subtitles go when their video is replaced or removed
}

type LibraryRefresher interface {
	Service
	// Refresh tells the media server that one folder changed.
	Refresh(ctx context.Context, folder string) error
}

// MediaLibrary is one library of a media server. Risky names its settings that are on and make the
// server read whole files, which a debrid service then has to send. The names are the server's own.
// Order is whose episode numbers it follows, or empty if it isn't about shows or doesn't say.
type MediaLibrary struct {
	Name    string
	Folders []string
	Risky   []string
	Order   string
}

// Whose order of episodes a library follows.
const (
	ByTMDB = "TMDB"
	ByTVDB = "TheTVDB"
)

// Inspector is a media server that can show how it's set up. The first list is settings of the whole server.
type Inspector interface {
	Service
	Inspect(ctx context.Context) ([]string, []MediaLibrary, error)
}

// Viewed is how far one person got with an episode on a media server.
type Viewed struct {
	User     string `json:"user"`
	Name     string `json:"name"` // theirs
	Item     string `json:"item"` // the server's own name for it
	Path     string `json:"path"`
	Watched  bool   `json:"watched"`
	Count    int    `json:"count"`
	Position int64  `json:"position"` // in milliseconds
	Length   int64  `json:"length"`
	At       string `json:"at"` // when, as the server writes it
	Favorite bool   `json:"favorite"`
}

// Alike reports whether two are as far. When it was watched doesn't matter, since not every server can be told.
func (v Viewed) Alike(o Viewed) bool {
	gap := v.Position - o.Position
	return v.Watched == o.Watched && v.Favorite == o.Favorite && gap < 5000 && gap > -5000
}

// Keeper is a media server that can be told how far people are. Servers remember that by an episode's number,
// so it has to be moved when files get other numbers.
type Keeper interface {
	Service
	// Others says in plain words whose progress it can't move, or nothing if it can move everyone's.
	Others(ctx context.Context) (string, error)
	// Viewed lists the episodes with a file in a show's folder, for everyone it can.
	Viewed(ctx context.Context, folder string, show *Show) ([]Viewed, error)
	// SetViewed makes one of those the same as another.
	SetViewed(ctx context.Context, now, want Viewed) error
	// Renew looks up a show's titles and descriptions again.
	Renew(ctx context.Context, folder string, show *Show) error
}

// Playing is something being watched right now, paused or not.
type Playing struct {
	Episode        bool
	TMDB           int    // a movie's, if known
	Title          string // the movie's, or the show's
	Season, Number int
	// Session, Position and Paused are given by servers that can go on listing something long after
	// it stopped, because the player's last message never arrived.
	Session  string
	Position int64
	Paused   bool
}

// Watcher is a media server that can tell what's being played.
type Watcher interface {
	Service
	Playing(ctx context.Context) ([]Playing, error)
}

// Refused means a service won't take a release. Forever is set when that's for policy reasons:
// such a release must never be offered to that service again.
type Refused struct {
	Message  string
	Forever  bool
	Uncached bool // it only isn't there yet
	Broken   bool // it was added, but its file can't be read
	Passing  bool // it was only a hiccup, so it can be tried again any time
	Days     int  // how long to leave it alone, if not a day
	Limit    bool // it would break a limit set in Cachearr, so nothing is wrong with it
}

func (r *Refused) Error() string { return r.Message }

// Message is one notification, in plain text.
type Message struct {
	Title  string
	Text   string
	Link   string   // a page of Cachearr, or empty
	Events []string // what it's about, for programs that read it
	At     time.Time
}

// NotifierService sends messages to a place the admin chose.
type NotifierService interface {
	Service
	Send(context.Context, Message) error
}

// Mailer can also write to one person.
type Mailer interface {
	NotifierService
	Shared() bool // has addresses of its own to send to
	SendTo(ctx context.Context, address string, m Message) error
}

// Stored is one file in a storage.
type Stored struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	At   int64  `json:"at"`
}

// Store keeps files. Names have no folders in them.
type Store interface {
	Service
	Put(ctx context.Context, name, path string) error // path is the local file to copy
	Files(ctx context.Context) ([]Stored, error)
	Get(ctx context.Context, name string) (io.ReadCloser, error)
	Delete(ctx context.Context, name string) error
}

// Scores are what others think of a title. Zero, or no critics, means that isn't known.
type Scores struct {
	IMDB    float64 `json:"imdb"` // of 10
	Votes   int     `json:"votes"`
	Critics *int    `json:"critics"` // Rotten Tomatoes' percentage
}

// OrNil leaves out scores that say nothing.
func (s *Scores) OrNil() *Scores {
	if s == nil || s.IMDB == 0 && s.Critics == nil {
		return nil
	}
	return s
}

// Rater knows the scores of a title by its IMDb number, or returns nil.
type Rater interface {
	Scores(ctx context.Context, imdb string) (*Scores, error)
}
