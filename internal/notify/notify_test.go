package notify

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/auth"
	"cachearr/internal/db"
	"cachearr/internal/events"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/live"
	"cachearr/internal/remote"
	"cachearr/internal/secret"
)

type sent struct {
	to string
	adapter.Message
}

type box struct {
	mu   sync.Mutex
	got  []sent
	fail bool
}

func (b *box) take() []sent { b.mu.Lock(); defer b.mu.Unlock(); x := b.got; b.got = nil; return x }

type chat struct{ b *box }

func (c *chat) Check(context.Context) adapter.Health              { return adapter.Health{State: adapter.OK} }
func (c *chat) Send(ctx context.Context, m adapter.Message) error { return c.put("", m) }
func (c *chat) put(to string, m adapter.Message) error {
	c.b.mu.Lock()
	defer c.b.mu.Unlock()
	if c.b.fail {
		return &remote.Outage{Message: "It's down."}
	}
	c.b.got = append(c.b.got, sent{to, m})
	return nil
}

type post struct {
	chat
	to string
}

func (p *post) Shared() bool                                                  { return p.to != "" }
func (p *post) SendTo(ctx context.Context, a string, m adapter.Message) error { return p.put(a, m) }

type rig struct {
	*Service
	t          *testing.T
	chat, mail *box
	now        time.Time
	conn       *integrations.Service
}

func setup(t *testing.T) *rig {
	d, err := db.Open(t.Context(), filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	k, err := secret.LoadOrCreate(filepath.Join(t.TempDir(), "k"), func() (bool, error) { return true, nil })
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, chat: &box{}, mail: &box{}, now: time.Now().Truncate(time.Second)}
	reg := adapter.NewRegistry()
	reg.Register(adapter.Definition{Kind: adapter.Notifier, Type: "chat", Name: "Chat", New: func(adapter.Values) (adapter.Service, error) { return &chat{r.chat}, nil }})
	reg.Register(adapter.Definition{Kind: adapter.Notifier, Type: "email", Name: "Email", Fields: []adapter.Field{{Key: "to", Type: adapter.Text}}, New: func(v adapter.Values) (adapter.Service, error) { return &post{chat{r.mail}, v["to"]}, nil }})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := live.New()
	r.conn = integrations.New(d, k, reg, jobs.New(d, log), hub)
	r.Service = New(d, r.conn, auth.New(d, k), hub, log)
	r.Service.Now = func() time.Time { return r.now }
	return r
}

func (r *rig) must(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) add(typ string) string {
	i, err := r.conn.Save(r.t.Context(), "admin", "", integrations.Input{Type: typ})
	r.must(err)
	return i.ID
}

func (r *rig) event(ref, actor, action, subject, detail string) {
	r.must(events.AddFor(r.t.Context(), r.db, ref, actor, action, subject, detail))
}

// after moves the clock and does a round.
func (r *rig) after(d time.Duration) {
	r.must(r.Round(r.t.Context()))
	r.now = r.now.Add(d)
	r.must(r.Round(r.t.Context()))
}

func TestGrouping(t *testing.T) {
	r := setup(t)
	id := r.add("chat")
	r.must(r.SaveAddress(t.Context(), "admin", "https://c.example/"))
	r.after(time.Hour)
	if got := r.chat.take(); len(got) != 0 {
		t.Fatalf("told about settings: %+v", got)
	}
	r.event("M1", events.System, "movie.linked", "Sintel", "Sintel.2010.2160p")
	r.event("M1", events.System, "movie.switched", "Sintel", "off by default")
	r.after(time.Minute)
	if got := r.chat.take(); len(got) != 0 {
		t.Fatal("too soon")
	}
	r.after(2 * time.Minute)
	got := r.chat.take()
	if len(got) != 1 || got[0].Title != "Sintel is ready to watch" || got[0].Text != "Sintel.2010.2160p" || got[0].Link != "https://c.example/movies/M1" {
		t.Fatalf("%+v", got)
	}
	for range 50 {
		r.event("S1", events.System, "show.linked", "Open Show", "S01E01: x")
	}
	r.event("", events.System, "integration.health_error", "Decypharr", "Couldn't reach Decypharr.")
	r.after(3 * time.Minute)
	got = r.chat.take()
	if len(got) != 1 || got[0].Title != "2 updates from Cachearr" || !strings.Contains(got[0].Text, "Open Show is ready to watch (50 updates)") || !strings.Contains(got[0].Text, "Couldn't reach Decypharr.") || got[0].Link != "https://c.example/" {
		t.Fatalf("%+v", got)
	}
	// Working again is only news after a problem.
	r.event("", events.System, "integration.health_ok", "Decypharr", "")
	r.event("", events.System, "integration.health_ok", "TorBox", "")
	r.after(3 * time.Minute)
	if got := r.chat.take(); len(got) != 1 || got[0].Title != "Decypharr works again" {
		t.Fatalf("%+v", got)
	}

	// A failed message is kept, and tried again more and more slowly.
	r.chat.fail = true
	r.event("", events.System, "health.paused", "", "9 of 10 files failed within an hour.")
	r.after(3 * time.Minute)
	p, err := r.Channels(t.Context())
	r.must(err)
	if c := p.Channels[0]; c.Trouble != "It's down." || c.Waiting != 1 {
		t.Fatalf("%+v", c)
	}
	r.chat.fail = false
	r.after(2 * time.Minute)
	if got := r.chat.take(); len(got) != 1 || got[0].Title != "Repairs are paused" {
		t.Fatalf("%+v", got)
	}
	r.after(time.Hour)
	if got := r.chat.take(); len(got) != 0 {
		t.Error("sent twice")
	}
	r.must(r.Test(t.Context(), id))
	if got := r.chat.take(); len(got) != 1 || got[0].Link != "https://c.example/" {
		t.Errorf("%+v", got)
	}
	if r.SaveAddress(t.Context(), "admin", "javascript:alert(1)") == nil || r.SaveAddress(t.Context(), "admin", "https://a|b") == nil {
		t.Error("took a bad address")
	}
}

func TestTimes(t *testing.T) {
	at := func(s string) time.Time { x, _ := time.ParseInLocation("2006-01-02 15:04", s, time.UTC); return x }
	o := usual(shared)
	o.Quiet = true
	for in, want := range map[string]string{
		"2026-03-01 12:00": "2026-03-01 12:02", "2026-03-01 21:59": "2026-03-02 07:00", "2026-03-01 23:30": "2026-03-02 07:00",
		"2026-03-02 03:00": "2026-03-02 07:00", "2026-03-02 06:58": "2026-03-02 07:00", "2026-03-02 07:00": "2026-03-02 07:02",
	} {
		if got := o.due(at(in)); !got.Equal(at(want)) {
			t.Errorf("%s: %s, not %s", in, got, want)
		}
	}
	o.Digest = true
	if got := o.due(at("2026-03-01 09:01")); !got.Equal(at("2026-03-02 09:00")) {
		t.Error(got)
	}
	o.To = o.From
	if o.check(shared) == nil {
		t.Error("took quiet hours without an end")
	}
	o.Quiet, o.At = false, "9:5"
	if o.check(shared) == nil {
		t.Error("took a bad time")
	}
	o.At, o.Events = "09:00", []string{"ready", "nonsense", "mine_ready"}
	if err := o.check(shared); err != nil || !slices.Equal(o.Events, []string{"ready"}) {
		t.Error(err, o.Events)
	}
}

func TestQuietAndDigest(t *testing.T) {
	r := setup(t)
	id := r.add("chat")
	r.now = time.Date(r.now.Year(), r.now.Month(), r.now.Day(), 12, 0, 0, 0, r.now.Location())
	o := usual(shared)
	o.Digest, o.At = true, "18:00"
	r.must(r.SaveChannel(t.Context(), "admin", id, o))
	r.event("M1", events.System, "movie.linked", "Sintel", "")
	r.event("M2", events.System, "movie.linked", "Big Buck Bunny", "")
	r.must(r.Round(t.Context()))
	r.after(5 * time.Hour)
	if got := r.chat.take(); len(got) != 0 {
		t.Fatal("too soon")
	}
	r.after(time.Hour)
	if got := r.chat.take(); len(got) != 1 || !strings.Contains(got[0].Text, "• Sintel is ready to watch\n• Big Buck Bunny is ready to watch") {
		t.Fatalf("%+v", got)
	}
	// Changing one's mind applies to what's waiting too.
	r.event("M1", events.System, "movie.linked", "Sintel", "")
	r.must(r.Round(t.Context()))
	o.Events = []string{"requested"}
	r.must(r.SaveChannel(t.Context(), "admin", id, o))
	r.after(48 * time.Hour)
	if got := r.chat.take(); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	if r.SaveChannel(t.Context(), "admin", "nope", o) == nil {
		t.Error("saved for a service that doesn't exist")
	}
}

func TestPeople(t *testing.T) {
	r := setup(t)
	r.add("email") // with no shared address, so it only writes to people
	ctx := t.Context()
	admin, err := r.users.Setup(ctx, "boss", "long enough pass")
	r.must(err)
	person := func(name, role string) string {
		u, err := r.users.Create(ctx, "boss", name, "long enough pass", role, auth.Details{Name: strings.ToUpper(name), Email: name + "@example.com"})
		r.must(err)
		return u.ID
	}
	sam, _ := person("sam", "limited"), person("kim", "limited")
	person("fay", "full")
	ask := func(id, user string) {
		_, err := r.db.Exec("INSERT INTO requests(id,user_id,kind,tmdb_id,title,year,poster,get,status,created_at) VALUES(?,?,'movie',?,'Sintel',2010,'','','pending',1)", id, user, len(id))
		r.must(err)
		r.event(id, "sam", "request.created", "Sintel", "")
	}
	ask("R1", sam)
	r.after(3 * time.Minute)
	if got := r.mail.take(); len(got) != 1 || got[0].to != "fay@example.com" || got[0].Title != "SAM requested Sintel (2010)" {
		t.Fatalf("%+v", got) // the admin has no address, and others may not approve
	}
	_, err = r.db.Exec("UPDATE requests SET status='approved',title_id='M1' WHERE id='R1'")
	r.must(err)
	r.event("R1", "fay", "request.approved", "Sintel", "")
	r.after(3 * time.Minute)
	if got := r.mail.take(); len(got) != 1 || got[0].to != "sam@example.com" || !strings.Contains(got[0].Title, "is approved") {
		t.Fatalf("%+v", got)
	}
	r.event("M1", events.System, "movie.linked", "Sintel", "x")
	r.event("M1", events.System, "movie.linked", "Sintel", "x") // a later repair isn't news to Sam
	r.after(3 * time.Minute)
	var mine []sent
	for _, m := range r.mail.take() {
		if m.to == "sam@example.com" && slices.Contains(m.Events, "mine_ready") {
			mine = append(mine, m)
		}
	}
	if len(mine) != 1 || strings.Contains(mine[0].Text, "updates. The latest") && strings.Contains(mine[0].Title, "You asked") {
		t.Fatalf("%+v", mine)
	}
	ask("R22", sam)
	r.event("R22", "fay", "request.declined", "Sintel", "Seen it.")
	r.after(3 * time.Minute)
	if got := r.mail.take(); !slices.ContainsFunc(got, func(m sent) bool { return m.to == "sam@example.com" && strings.Contains(m.Text, "Seen it.") }) {
		t.Fatalf("%+v", got)
	}

	// Nobody can ask for news their role doesn't cover.
	u, err := r.users.List(ctx)
	r.must(err)
	for _, x := range u {
		if x.ID == sam {
			o := usual(nil)
			x.Permissions = []auth.Permission{auth.ViewLibrary, auth.CreateRequests}
			o.Events = []string{"service_down", "requested", "mine_ready"}
			r.must(r.SaveMine(ctx, &x, o))
			m, err := r.Mine(ctx, &x)
			r.must(err)
			if !slices.Equal(m.Options.Events, []string{"mine_ready"}) || !m.Available {
				t.Errorf("%+v", m)
			}
			r.must(r.TestMine(ctx, &x))
			if r.TestMine(ctx, &x) == nil {
				t.Error("two tests in a row")
			}
		}
	}
	if r.TestMine(ctx, admin) == nil {
		t.Error("sent to nobody")
	}
}
