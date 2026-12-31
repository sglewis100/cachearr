package viewing

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/auth"
	"cachearr/internal/db"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/live"
	"cachearr/internal/remote"
	"cachearr/internal/secret"
)

// tv is a media server that says what a test tells it to.
type tv struct {
	next adapter.Viewings
	down bool
	last string // what it was asked with
}

func (*tv) Check(context.Context) adapter.Health { return adapter.Health{State: adapter.OK} }
func (*tv) Viewers(context.Context) ([]adapter.Viewer, error) {
	return []adapter.Viewer{{ID: "a", Name: "Ann"}, {ID: "b", Name: "Ben"}}, nil
}
func (s *tv) Viewings(_ context.Context, who, next string, known int) (*adapter.Viewings, error) {
	s.last = fmt.Sprint(who, " ", next, " ", known)
	if s.down {
		return nil, &remote.Outage{Message: "Couldn't reach it."}
	}
	v := s.next
	if who != "a" {
		v = adapter.Viewings{}
	}
	v.Next = "x"
	s.next = adapter.Viewings{}
	return &v, nil
}

// diary is a tracker.
type diary struct {
	got   *[]string
	key   string
	fail  *bool
	fresh adapter.Values
	rest  *time.Time
}

func (d *diary) Rest() time.Time { return *d.rest }

func (*diary) Check(context.Context) adapter.Health { return adapter.Health{State: adapter.OK} }
func (d *diary) Renewed() adapter.Values            { return d.fresh }
func (d *diary) Account(context.Context) (string, error) {
	if d.key == "wrong" {
		return "", &remote.Outage{Message: "Diary didn't accept the key."}
	}
	return "of " + d.key, nil
}
func (d *diary) Send(_ context.Context, list []adapter.Seen) (out []error, _ error) {
	for _, x := range list {
		if *d.fail {
			return out, &remote.Outage{Message: "Diary is down."}
		}
		if x.TMDB == 404 {
			out = append(out, &adapter.Unlisted{Message: "Diary doesn't have this movie."})
			continue
		}
		s := fmt.Sprintf("%s: %d %dx%d", d.key, x.TMDB, x.Season, x.Number)
		if x.Again {
			s += " again"
		}
		*d.got = append(*d.got, s)
		out = append(out, nil)
	}
	return out, nil
}

type rig struct {
	*Service
	t        *testing.T
	tvs      []*tv
	ids      []string
	now      time.Time
	ann, ben *auth.User
	got      []string
	fail     bool
	rest     time.Time
}

func setup(t *testing.T) *rig {
	ctx := t.Context()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	box, err := secret.LoadOrCreate(filepath.Join(t.TempDir(), "k"), func() (bool, error) { return true, nil })
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, now: time.Date(2026, 12, 30, 20, 0, 0, 0, time.Local)}
	reg, own := adapter.NewRegistry(), adapter.NewRegistry()
	for i := range 2 {
		x := &tv{}
		r.tvs = append(r.tvs, x)
		reg.Register(adapter.Definition{Kind: adapter.MediaServer, Type: fmt.Sprint("tv", i), Name: fmt.Sprint("TV", i), New: func(adapter.Values) (adapter.Service, error) { return x, nil }})
	}
	own.Register(adapter.Definition{Kind: adapter.Tracker, Type: "diary", Name: "Diary", Fields: []adapter.Field{{Key: "url", Label: "Address", Type: adapter.URL, Required: true}, {Key: "key", Label: "Key", Type: adapter.Secret, Required: true}},
		New: func(v adapter.Values) (adapter.Service, error) {
			return &diary{got: &r.got, fail: &r.fail, rest: &r.rest, key: v["key"]}, nil
		}})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	q, hub, users := jobs.New(d, log), live.New(), auth.New(d, box)
	conn := integrations.New(d, box, reg, q, hub)
	r.Service = New(d, box, own, conn, users, q, hub, log)
	r.Now = func() time.Time { return r.now }
	if r.ann, err = users.Setup(ctx, "ann", "a long password"); err != nil {
		t.Fatal(err)
	}
	if r.ben, err = users.Create(ctx, "ann", "ben", "a long password", "limited", auth.Details{}); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		x, err := conn.Save(ctx, "ann", "", integrations.Input{Type: fmt.Sprint("tv", i), Name: fmt.Sprint("TV", i)})
		if err != nil {
			t.Fatal(err)
		}
		r.ids = append(r.ids, x.ID)
		r.must(r.Link(ctx, "ann", x.ID, "a", r.ann.ID))
	}
	r.must(r.SaveOptions(ctx, r.ann, Options{On: true, Marks: true}))
	r.sync()
	return r
}

func (r *rig) must(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) sync() { r.t.Helper(); r.must(r.Sync(r.t.Context())) }

// tell has a server say something new.
func (r *rig) tell(n int, v adapter.Viewings) { r.t.Helper(); r.tvs[n].next = v; r.sync() }

// seen sums up a person's history, the oldest first: what, where, whether it's finished, and the minutes.
func (r *rig) seen() string {
	r.t.Helper()
	h, err := r.History(r.t.Context(), r.ann, Filter{})
	r.must(err)
	var out []string
	for _, e := range slices.Backward(h.Items) {
		s := e.Title
		if e.Kind == "episode" {
			s += fmt.Sprintf(" %dx%d", e.Season, e.Number)
		}
		s += " " + e.Server
		if !e.Finished {
			s += " part"
		}
		if e.ByHand {
			s += " hand"
		}
		if e.Again {
			s += " again"
		}
		out = append(out, fmt.Sprint(s, " ", e.Seconds/60))
	}
	return strings.Join(out, "; ")
}

func (r *rig) want(s string) {
	r.t.Helper()
	if got := r.seen(); got != s {
		r.t.Errorf("history is\n  %s\nand should be\n  %s", got, s)
	}
}

func (r *rig) sent(want ...string) {
	r.t.Helper()
	if !slices.Equal(r.got, want) {
		r.t.Errorf("the tracker got %q, not %q", r.got, want)
	}
	r.got = nil
}

const min42 = 42 * 60

func show(n int) adapter.Watched {
	return adapter.Watched{Episode: true, TMDB: 7225, Title: "One Step Beyond", Year: 1959, Season: 1, Number: n, Length: min42}
}

var film = adapter.Watched{TMDB: 10331, Title: "Night of the Living Dead", Year: 1968, Length: 96 * 60}

func (r *rig) ago(d time.Duration) int64 { return r.now.Add(-d).Unix() }

// play is how Emby and Jellyfin note that something was played.
func (r *rig) play(item string, from, long time.Duration) adapter.Play {
	at := r.now.Add(-from)
	return adapter.Play{Key: item + at.String(), Item: item, From: at.Unix(), At: at.Add(long).Unix(), Seconds: -1, Open: true}
}

func mark(item string, w adapter.Watched, watched bool, position int64) adapter.Mark {
	return adapter.Mark{Item: item, What: w, Watched: watched, Position: position}
}

// This is what the test servers did, step by step.
func TestPositionsBecomeViewings(t *testing.T) {
	r := setup(t)
	r.tell(0, adapter.Viewings{Plays: []adapter.Play{r.play("1", 20*time.Minute, 12*time.Minute)}, Marks: []adapter.Mark{mark("1", show(1), false, 720)}})
	r.want("One Step Beyond 1x1 TV0 part 12")
	r.now = r.now.Add(24 * time.Hour)
	r.tell(0, adapter.Viewings{Plays: []adapter.Play{r.play("1", time.Hour, 30*time.Minute)}, Marks: []adapter.Mark{mark("1", show(1), true, 0)}})
	r.want("One Step Beyond 1x1 TV0 42")
	c, err := r.Chart(t.Context(), r.ann, "days")
	r.must(err)
	if a, b := c.Bars[5], c.Bars[6]; a.EpisodeTime != 720 || a.Episodes != 0 || b.EpisodeTime != 1800 || b.Episodes != 1 || len(c.Bars) != 7 {
		t.Errorf("the days are %+v", c.Bars)
	}

	// The same again changes nothing.
	r.tell(0, adapter.Viewings{Plays: []adapter.Play{r.play("1", time.Hour, 30*time.Minute)}, Marks: []adapter.Mark{mark("1", show(1), true, 0)}})
	r.want("One Step Beyond 1x1 TV0 42")

	// By hand, without a play.
	r.tell(0, adapter.Viewings{Marks: []adapter.Mark{mark("2", show(2), true, 0)}})
	r.want("One Step Beyond 1x1 TV0 42; One Step Beyond 1x2 TV0 hand 0")

	// Watched again days later, looked into for a minute, and by hand after a part.
	r.now = r.now.Add(5 * 24 * time.Hour)
	r.tell(0, adapter.Viewings{Plays: []adapter.Play{r.play("1", 50*time.Minute, 42*time.Minute)}, Marks: []adapter.Mark{mark("1", show(1), true, 0)}})
	r.now = r.now.Add(3 * 24 * time.Hour)
	r.tell(0, adapter.Viewings{Plays: []adapter.Play{r.play("1", 5*time.Minute, time.Minute)}, Marks: []adapter.Mark{mark("1", show(1), true, 0), mark("3", show(3), false, 600)}})
	r.now = r.now.Add(time.Hour)
	r.tell(0, adapter.Viewings{Marks: []adapter.Mark{mark("3", show(3), true, 0)}})
	r.want("One Step Beyond 1x1 TV0 42; One Step Beyond 1x2 TV0 hand 0; One Step Beyond 1x1 TV0 again 42; One Step Beyond 1x3 TV0 hand 10")
}

func TestServersCountOnce(t *testing.T) {
	r := setup(t)
	done := func(key string, ago time.Duration, seconds int64) adapter.Viewings {
		return adapter.Viewings{Plays: []adapter.Play{{Key: key, Item: "f", What: film, At: r.ago(ago), Position: film.Length, Seconds: seconds, Finished: true}}, Marks: []adapter.Mark{mark("f", film, true, 0)}}
	}
	r.tell(0, done("p1", 2*time.Hour, 90*60))
	r.tell(1, done("q1", time.Hour, -1))
	r.want("Night of the Living Dead TV0 90")
	// The other server's mark, without a play, isn't another viewing either.
	r.tell(1, adapter.Viewings{Marks: []adapter.Mark{mark("g", film, true, 0)}})
	r.want("Night of the Living Dead TV0 90")
	r.now = r.now.Add(4 * 24 * time.Hour)
	r.tell(1, done("q2", time.Hour, -1))
	r.want("Night of the Living Dead TV0 90; Night of the Living Dead TV1 again 96")

	// Begun on one and finished on the other.
	r.tell(0, adapter.Viewings{Plays: []adapter.Play{{Key: "p2", Item: "4", What: show(4), At: r.ago(3 * time.Hour), Position: 1200, Seconds: 1150}}})
	r.tell(1, adapter.Viewings{Plays: []adapter.Play{r.play("44", 2*time.Hour, 22*time.Minute)}, Marks: []adapter.Mark{mark("44", show(4), true, 0)}})
	if s := r.seen(); !strings.Contains(s, "; One Step Beyond 1x4 TV1 41;") {
		t.Error(s)
	}
}

// A server can mark something watched before it says that it was played.
func TestPlayAfterMark(t *testing.T) {
	r := setup(t)
	r.tell(0, adapter.Viewings{Marks: []adapter.Mark{mark("f", film, true, 0)}})
	r.want("Night of the Living Dead TV0 hand 0")
	r.now = r.now.Add(15 * time.Minute)
	r.tell(0, adapter.Viewings{Plays: []adapter.Play{{Key: "p", Item: "f", What: film, At: r.ago(time.Minute), Position: film.Length, Seconds: 5400, Finished: true}}})
	r.want("Night of the Living Dead TV0 90")
	// The credits, a moment later.
	r.tell(0, adapter.Viewings{Plays: []adapter.Play{{Key: "p3", Item: "f", What: film, At: r.ago(0), Start: 5400, Position: 5700, Seconds: 300}}})
	r.want("Night of the Living Dead TV0 95")
}

func TestFirstRead(t *testing.T) {
	r := setup(t)
	_, err := r.db.Exec("UPDATE viewers SET next=''")
	r.must(err)
	old, undated, recent := mark("1", show(1), true, 0), mark("2", show(2), true, 0), mark("3", show(3), true, 0)
	old.At, recent.At = r.ago(300*24*time.Hour), r.ago(24*time.Hour)
	r.tell(0, adapter.Viewings{Since: r.ago(30 * 24 * time.Hour), Marks: []adapter.Mark{undated, old, recent}, All: true})
	r.want("One Step Beyond 1x2 TV0 hand 0; One Step Beyond 1x1 TV0 42; One Step Beyond 1x3 TV0 hand 0")
	// What has no date goes to a tracker only when it's asked for.
	r.must(r.Connect(t.Context(), r.ann, "diary", adapter.Values{"url": "http://diary", "key": "ann"}))
	m, err := r.Mine(t.Context(), r.ann)
	if err != nil || m.Trackers[0].Older != 2 || m.Trackers[0].Undated != 1 {
		t.Errorf("%+v %v", m, err)
	}
	for i, undated := range []bool{false, true, true} {
		if n, err := r.SendOlder(t.Context(), r.ann, "diary", undated); err != nil || n != []int64{2, 1, 0}[i] {
			t.Error(i, n, err)
		}
	}
	if m, err = r.Mine(t.Context(), r.ann); err != nil || m.Trackers[0].Older+m.Trackers[0].Undated != 0 {
		t.Errorf("%+v %v", m, err)
	}
	if r.tell(0, adapter.Viewings{}); r.tvs[0].last != "a x 3" {
		t.Error("then it was asked with", r.tvs[0].last)
	}
	// Unticked and ticked again.
	r.tell(0, adapter.Viewings{Marks: []adapter.Mark{undated, old}, All: true})
	if r.tell(0, adapter.Viewings{}); r.tvs[0].last != "a x 2" {
		t.Error("then it was asked with", r.tvs[0].last)
	}
	r.now = r.now.Add(25 * time.Hour)
	if r.tell(0, adapter.Viewings{}); r.tvs[0].last != "a x -1" {
		t.Error("a day later it was asked with", r.tvs[0].last)
	}
}

func TestRemovedStaysAway(t *testing.T) {
	r := setup(t)
	ctx := t.Context()
	v := adapter.Viewings{Plays: []adapter.Play{{Key: "p", Item: "f", What: film, At: r.ago(time.Hour), Seconds: -1, Finished: true}}, Marks: []adapter.Mark{mark("f", film, true, 0)}}
	r.tell(0, v)
	h, err := r.History(ctx, r.ann, Filter{})
	r.must(err)
	if err := r.Remove(ctx, r.ben, h.Items[0].ID); !errors.Is(err, integrations.ErrNotFound) {
		t.Error("someone else could remove it:", err)
	}
	if h, err := r.History(ctx, r.ben, Filter{}); err != nil || len(h.Items) > 0 || len(h.Servers) > 0 {
		t.Error("someone else could see it:", h, err)
	}
	r.must(r.Remove(ctx, r.ann, h.Items[0].ID))
	r.tell(1, v)
	r.tell(0, v)
	r.want("")
	if err := r.Forget(ctx, r.ann); err == nil {
		t.Error("the history went while it's on")
	}
	r.must(r.SaveOptions(ctx, r.ann, Options{}))
	r.must(r.Forget(ctx, r.ann))
	r.tell(0, v)
	r.want("")
}

func TestTrackers(t *testing.T) {
	r := setup(t)
	ctx := t.Context()
	n := 0
	film := func(tmdb int, ago time.Duration) adapter.Viewings {
		n++
		w := adapter.Watched{TMDB: tmdb, Title: fmt.Sprint("Film ", tmdb), Year: 1950, Length: 5400}
		return adapter.Viewings{Plays: []adapter.Play{{Key: fmt.Sprint("k", n), Item: fmt.Sprint(tmdb), What: w, At: r.ago(ago), Position: 5400, Seconds: -1, Finished: true}}}
	}
	r.tell(0, film(1, time.Hour))
	diary := adapter.Values{"url": "http://diary:80", "key": "wrong"}
	if err := r.Connect(ctx, r.ann, "diary", diary); err == nil || err.Error() != "Diary didn't accept the key." {
		t.Error("a wrong key gave", err)
	}
	diary["key"] = "ann"
	r.must(r.Connect(ctx, r.ann, "diary", diary))
	r.sync()
	r.sent() // nothing from before
	r.now = r.now.Add(time.Hour)
	r.tell(0, film(2, time.Minute))
	r.sent("ann: 2 0x0")
	r.sync()
	r.sent()

	m, err := r.Mine(ctx, r.ann)
	r.must(err)
	if x := m.Trackers[0]; x.Older != 1 || x.Waiting != 0 || x.Account != "of ann" || !slices.Equal(x.SecretsSet, []string{"key"}) || x.Settings["key"] != "" {
		t.Errorf("it shows as %+v", x)
	}
	if n, err := r.SendOlder(ctx, r.ann, "diary", false); n != 1 || err != nil {
		t.Error(n, err)
	}
	r.sync()
	r.sent("ann: 1 0x0 again")

	// It's down, then tries again later, and knows that it did.
	r.fail = true
	r.tell(0, film(3, time.Minute))
	if m, _ = r.Mine(ctx, r.ann); m.Trackers[0].Trouble != "Diary is down." || m.Trackers[0].Waiting != 1 {
		t.Errorf("while it's down it shows as %+v", m.Trackers[0])
	}
	r.fail = false
	r.sync()
	r.sent() // not yet
	r.now = r.now.Add(15 * time.Minute)
	r.sync()
	r.sent("ann: 3 0x0 again")
	r.tell(0, film(404, time.Minute))
	r.tell(0, film(0, time.Minute))
	if m, _ = r.Mine(ctx, r.ann); m.Trackers[0].Trouble != "" || m.Trackers[0].Unknown != 2 {
		t.Errorf("then it shows as %+v", m.Trackers[0])
	}

	// A show that follows TheTVDB goes by TMDB's numbers.
	_, err = r.db.Exec(`INSERT INTO shows(id,tmdb_id,title,year,data,profile,kind,follow,refreshed_at,created_at,numbering) VALUES('S',7225,'One Step Beyond',1959,'{}','p','standard',1,0,0,'TheTVDB');
		INSERT INTO episodes(show_id,season,number,title,overview,aired,air_at,runtime,wanted,tmdb) VALUES('S',1,5,'','','',0,0,1,'2.3'),('S',1,6,'','','',0,0,1,'')`)
	r.must(err)
	r.tell(0, adapter.Viewings{Plays: []adapter.Play{{Key: "e5", Item: "5", What: show(5), At: r.now.Unix(), Seconds: -1, Finished: true}, {Key: "e6", Item: "6", What: show(6), At: r.now.Unix(), Seconds: -1, Finished: true}}})
	r.sent("ann: 7225 2x3")
	s, err := r.Seen(ctx, r.ann)
	if err != nil || !slices.Equal(s.Episodes["S"], []string{"1x5", "1x6"}) || len(s.Shows) != 0 {
		t.Error(s, err)
	}
	// The show has its mark once everything in the library is watched.
	_, err = r.db.Exec("UPDATE episodes SET link='x'")
	r.must(err)
	if s, err = r.Seen(ctx, r.ann); err != nil || !slices.Equal(s.Shows, []string{"S"}) {
		t.Error(s, err)
	}
	_, err = r.db.Exec("INSERT INTO episodes(show_id,season,number,title,overview,aired,air_at,runtime,wanted,link) VALUES('S',1,40,'','','',0,0,1,'x')")
	r.must(err)
	if s, err = r.Seen(ctx, r.ann); err != nil || len(s.Shows) != 0 {
		t.Error(s, err)
	}

	// Someone who doesn't manage services can only use an address an admin uses.
	if err := r.Connect(ctx, r.ben, "diary", adapter.Values{"url": "http://router", "key": "ben"}); err == nil || !strings.Contains(err.Error(), "Ask an admin") {
		t.Error("another address gave", err)
	}
	r.must(r.Connect(ctx, r.ben, "diary", adapter.Values{"url": "http://diary:80", "key": "ben"}))
	r.sync()
	r.sent()
	// A new address never gets the saved key.
	var bad integrations.FieldErrors
	if err := r.Connect(ctx, r.ann, "diary", adapter.Values{"url": "http://elsewhere"}); !errors.As(err, &bad) || bad["key"] == "" {
		t.Error("a new address gave", err)
	}
	r.must(r.Disconnect(ctx, r.ann, "diary"))
	if m, _ := r.Mine(ctx, r.ann); len(m.Trackers) != 0 {
		t.Error("it's still there")
	}
}

// What doesn't fit in one go follows two minutes later, unless the tracker wants to be left alone.
func TestSports(t *testing.T) {
	r := setup(t)
	r.now = r.now.Add(-12 * time.Hour)
	r.must(r.Connect(t.Context(), r.ann, "diary", adapter.Values{"url": "http://diary:80", "key": "ann"}))
	r.now = r.now.Add(12 * time.Hour)
	for _, q := range []string{"INSERT INTO sport_leagues(id,name,sport,start,begin,created_at) VALUES('l','UFC','Combat',8,'2026-01-01',0)",
		"INSERT INTO sport_events(id,league_id,name,day,ends) VALUES('ev-1','l','UFC 331: Pereira vs Ankalaev','2026-09-12',0),('raw-4','l','WWE Raw #1704','2026-09-07',0)",
		`INSERT INTO sport_files(event_id,part,service_id,service,hash,title,target,size,score,points,link,shown,year,season,number,linked_at,check_at) VALUES
			('ev-1','','x','TorBox','h','r','t',1,1,'[]','a','UFC 331: Pereira vs Ankalaev',2026,0,0,0,0),('raw-4','','x','TorBox','h','r','t',1,1,'[]','b','WWE Raw',0,2026,907,0,0)`} {
		if _, err := r.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	fight := adapter.Watched{Title: "UFC 331 - Pereira vs Ankalaev", Year: 2026, Length: 3 * 3600}
	raw := adapter.Watched{Episode: true, Title: "WWE Raw", Season: 2026, Number: 907, Name: "Episode 907", Length: 3 * 3600}
	r.tell(0, adapter.Viewings{Marks: []adapter.Mark{mark("1", fight, true, 0), mark("2", raw, true, 0), mark("3", film, true, 0)}, Plays: []adapter.Play{r.play("1", 5*time.Hour, 3*time.Hour), r.play("2", 9*time.Hour, 3*time.Hour), r.play("3", 2*time.Hour, time.Hour)}})
	h, err := r.History(t.Context(), r.ann, Filter{Kind: "sport"})
	r.must(err)
	if len(h.Items) != 2 || h.Events != 2 || h.Movies != 0 || h.Items[0].Title != "UFC 331: Pereira vs Ankalaev" || h.Items[0].Library != "sports/ev-1" || h.Items[1].Episode != "WWE Raw #1704" || !slices.Equal(h.Sports, []string{"Combat"}) {
		t.Errorf("%+v", h)
		for _, e := range h.Items {
			t.Errorf("%+v", e)
		}
	}
	r.sent("ann: 10331 0x0") // the film, and nothing else
	c, err := r.Chart(t.Context(), r.ann, "days")
	r.must(err)
	if b := c.Bars[6]; b.Sports != 2 || b.Movies != 1 || b.Episodes != 0 || b.SportTime == 0 {
		t.Errorf("%+v", b)
	}
	// Known also after its file is gone.
	if _, err := r.db.Exec("DELETE FROM sport_files"); err != nil {
		t.Fatal(err)
	}
	r.tell(1, adapter.Viewings{Marks: []adapter.Mark{mark("1", fight, true, 0)}})
	if h, err = r.History(t.Context(), r.ann, Filter{Kind: "movie"}); err != nil || len(h.Items) != 1 {
		t.Errorf("%+v %v", h, err)
	}
}

func TestBacklog(t *testing.T) {
	r := setup(t)
	ctx := t.Context()
	r.now = time.Now() // as the job queue goes by the real time
	r.must(r.Connect(ctx, r.ann, "diary", adapter.Values{"url": "http://diary:80", "key": "ann"}))
	r.sync()
	_, err := r.db.Exec("DELETE FROM jobs") // nothing runs them here
	r.must(err)
	many := func(from, n int) (v adapter.Viewings) {
		for i := range n {
			id := from + i
			v.Plays = append(v.Plays, adapter.Play{Key: fmt.Sprint("k", id), Item: fmt.Sprint(id), What: adapter.Watched{TMDB: id, Title: fmt.Sprint("Film ", id), Length: 5400}, At: r.now.Unix(), Position: 5400, Seconds: -1, Finished: true})
		}
		return v
	}
	r.tell(0, many(1000, batch*batches+5))
	if len(r.got) != batch*batches {
		t.Error("one go sent", len(r.got))
	}
	m, err := r.Mine(ctx, r.ann)
	r.must(err)
	if x := m.Trackers[0]; x.Waiting != 5 || x.Resting || x.NextAt < r.now.Unix()+100 || x.NextAt > time.Now().Unix()+125 {
		t.Errorf("then it shows as %+v", x)
	}
	r.got = nil
	r.must(r.goOn(ctx))
	if len(r.got) != 5 {
		t.Error("the second go sent", len(r.got))
	}

	// It says after the first batch that it's enough for today.
	r.got, r.rest = nil, r.now.Add(5*time.Hour)
	r.tell(0, many(5000, batch+50))
	if m, err = r.Mine(ctx, r.ann); err != nil || len(r.got) != batch {
		t.Error(err, len(r.got))
	}
	if x := m.Trackers[0]; x.Waiting != 50 || !x.Resting || x.Trouble != "" || x.NextAt != r.rest.Unix() {
		t.Errorf("while it rests it shows as %+v", x)
	}
	r.sync()
	r.must(r.goOn(ctx))
	if len(r.got) != batch {
		t.Error("it was sent more while it rests")
	}
	r.rest, r.now = time.Time{}, r.now.Add(6*time.Hour)
	r.sync()
	if m, err = r.Mine(ctx, r.ann); err != nil || len(r.got) != batch+50 || m.Trackers[0].Resting || m.Trackers[0].NextAt != 0 {
		t.Errorf("the next day: %v %d %+v", err, len(r.got), m.Trackers[0])
	}
}

func TestServerDown(t *testing.T) {
	r := setup(t)
	r.tvs[0].down = true
	r.tell(1, adapter.Viewings{Marks: []adapter.Mark{mark("f", film, true, 0)}})
	r.want("Night of the Living Dead TV1 hand 0")
	m, err := r.Mine(t.Context(), r.ann)
	if err != nil || m.Servers[0].Trouble != "Couldn't reach it." || m.Servers[1].Trouble != "" {
		t.Errorf("%+v %v", m.Servers, err)
	}
	r.tvs[0].down = false
	r.sync()
	if m, _ = r.Mine(t.Context(), r.ann); m.Servers[0].Trouble != "" {
		t.Error("the trouble stays")
	}
}

func TestLinks(t *testing.T) {
	r := setup(t)
	ctx := t.Context()
	list, err := r.Accounts(ctx)
	if err != nil || len(list) != 2 || list[0].Accounts[0].User != r.ann.ID || list[0].Accounts[1].User != "" {
		t.Fatalf("%+v %v", list, err)
	}
	r.must(r.Link(ctx, "ann", r.ids[0], "a", r.ben.ID))
	if err := r.Link(ctx, "ann", r.ids[0], "nobody", r.ben.ID); !errors.Is(err, integrations.ErrNotFound) {
		t.Error("an account that isn't there gave", err)
	}
	r.tell(0, adapter.Viewings{Marks: []adapter.Mark{mark("f", film, true, 0)}}) // Ben didn't turn it on
	if h, _ := r.History(ctx, r.ben, Filter{}); len(h.Items) != 0 {
		t.Error("it was read without being asked for")
	}
	r.must(r.Link(ctx, "ann", r.ids[0], "a", ""))
	if m, _ := r.Mine(ctx, r.ben); len(m.Servers[0].Accounts) != 0 {
		t.Error("it's still linked")
	}
}

func TestBars(t *testing.T) {
	now := time.Date(2026, 3, 31, 9, 0, 0, 0, time.Local)
	for span, want := range map[string]string{"days": "2026-03-25 2026-03-31 7", "weeks": "2026-03-04 2026-03-31 4", "months": "2025-04-01 2026-03-31 12"} {
		b, _ := bars(span, now)
		if got := fmt.Sprint(b[0].From, " ", b[len(b)-1].To, " ", len(b)); got != want {
			t.Errorf("%s: %s, not %s", span, got, want)
		}
	}
}
