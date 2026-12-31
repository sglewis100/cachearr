package notify

import (
	"context"
	"encoding/json"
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

type post struct{ chat }

func (p *post) SendTo(ctx context.Context, a string, m adapter.Message) error { return p.put(a, m) }

// own is someone's own service. What it was opened with shows in who it sends to.
type own struct {
	b   *box
	typ string
	v   adapter.Values
}

func (o *own) Check(context.Context) adapter.Health {
	if o.v["topic"] == "bad" {
		return remote.Failed("ntfy doesn't allow this topic to be used.", "Check the topic.")
	}
	return adapter.Health{State: adapter.OK}
}
func (o *own) Send(_ context.Context, m adapter.Message) error {
	return (&chat{o.b}).put(strings.Join([]string{o.typ, o.v["url"], o.v["token"], o.v["chat"] + o.v["topic"] + o.v["webhook"]}, "|"), m)
}

type rig struct {
	*Service
	t          *testing.T
	chat, mail *box
	own        *box // what people's own services got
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
	r := &rig{t: t, chat: &box{}, mail: &box{}, own: &box{}, now: time.Now().Truncate(time.Second)}
	reg := adapter.NewRegistry()
	reg.Register(adapter.Definition{Kind: adapter.Notifier, Type: "email", Name: "Email", New: func(adapter.Values) (adapter.Service, error) { return &post{chat{r.mail}}, nil }})
	reg.Register(adapter.Definition{Kind: adapter.Notifier, Type: "ntfy", Name: "Ntfy", Fields: []adapter.Field{{Key: "url", Label: "Address", Type: adapter.URL, Required: true}}, New: func(adapter.Values) (adapter.Service, error) { return &chat{r.chat}, nil }})
	mine := adapter.NewRegistry()
	for typ, fields := range map[string][]adapter.Field{
		"ntfy":      {{Key: "url", Label: "Address", Type: adapter.URL, Required: true, Default: publicNtfy}, {Key: "topic", Label: "Topic", Type: adapter.Secret, Required: true}},
		"webhook":   {{Key: "webhook", Label: "Address", Type: adapter.Secret, Address: true, Required: true}, {Key: "authorization", Type: adapter.Secret}},
		"apprise":   {{Key: "url", Label: "Address", Type: adapter.URL, Required: true}, {Key: "key", Type: adapter.Secret, Required: true}},
		"addresses": {{Key: "to", Label: "Send to", Type: adapter.Text, Required: true}},
	} {
		mine.Register(adapter.Definition{Kind: adapter.Notifier, Type: typ, Name: strings.ToUpper(typ[:1]) + typ[1:], Fields: fields, New: func(v adapter.Values) (adapter.Service, error) {
			if typ == "webhook" {
				return &chat{r.chat}, nil
			}
			return &own{r.own, typ, v}, nil
		}})
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := live.New()
	r.conn = integrations.New(d, k, reg, jobs.New(d, log), hub)
	r.Service = New(d, k, mine, r.conn, auth.New(d, k), hub, log)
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

// boss is an admin with a webhook that gets everybody's news.
func (r *rig) boss() (*auth.User, string) {
	u, err := r.users.Setup(r.t.Context(), "boss", "long enough pass")
	r.must(err)
	u.Permissions = []auth.Permission{auth.ViewLibrary, auth.ManageLibrary, auth.ManageIntegrations, auth.ApproveRequests}
	o := usual(shared)
	return u, r.way(u, "", WayInput{Type: "webhook", Values: adapter.Values{"webhook": "http://x"}, Options: &o})
}

func (r *rig) way(u *auth.User, id string, in WayInput) string {
	r.t.Helper()
	id, err := r.SaveWay(r.t.Context(), u, id, in)
	r.must(err)
	return id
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
	boss, id := r.boss()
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
	p, err := r.Mine(t.Context(), boss)
	r.must(err)
	if c := p.Ways[0]; c.Trouble != "It's down." || c.Waiting != 1 {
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
	r.must(r.TestMine(t.Context(), boss, id))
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
		if got := o.due(at(in), 2*time.Minute); !got.Equal(at(want)) {
			t.Errorf("%s: %s, not %s", in, got, want)
		}
	}
	o.Digest = true
	if got := o.due(at("2026-03-01 09:01"), 2*time.Minute); !got.Equal(at("2026-03-02 09:00")) {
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
	boss, id := r.boss()
	r.now = time.Date(r.now.Year(), r.now.Month(), r.now.Day(), 12, 0, 0, 0, r.now.Location())
	o := usual(shared)
	o.Digest, o.At = true, "18:00"
	r.way(boss, id, WayInput{Options: &o})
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
	r.way(boss, id, WayInput{Options: &o})
	r.after(48 * time.Hour)
	if got := r.chat.take(); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	if _, err := r.SaveWay(t.Context(), boss, "nope", WayInput{Options: &o}); err == nil {
		t.Error("saved for a service that doesn't exist")
	}
}

func TestPeople(t *testing.T) {
	r := setup(t)
	r.add("email") // it writes to people at their own address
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
	if len(mine) != 1 || mine[0].Title != "Sintel is ready to watch" || mine[0].Text != "You asked for it, and it's here." {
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
			r.way(&x, email, WayInput{Options: &o})
			m, err := r.Mine(ctx, &x)
			r.must(err)
			if !slices.Equal(m.Email.Options.Events, []string{"mine_ready"}) || !m.Available {
				t.Errorf("%+v", m)
			}
			r.must(r.TestMine(ctx, &x, email))
			if r.TestMine(ctx, &x, email) == nil {
				t.Error("two tests in a row")
			}
		}
	}
	if r.TestMine(ctx, admin, email) == nil {
		t.Error("sent to nobody")
	}
}

func (r *rig) connect(typ string, v adapter.Values) string {
	i, err := r.conn.Save(r.t.Context(), "admin", "", integrations.Input{Type: typ, Name: "Our " + typ, Values: v})
	r.must(err)
	return i.ID
}

func TestOwnServices(t *testing.T) {
	r := setup(t)
	r.add("email")
	ctx := t.Context()
	_, err := r.users.Setup(ctx, "boss", "long enough pass")
	r.must(err)
	kim, err := r.users.Create(ctx, "boss", "kim", "long enough pass", "limited", auth.Details{})
	r.must(err)
	u := kim
	u.Permissions = []auth.Permission{auth.ViewLibrary, auth.CreateRequests}
	id := ""
	refused := func(typ string, v adapter.Values, why string) {
		t.Helper()
		if _, err := r.SaveWay(ctx, u, id, WayInput{Type: typ, Values: v}); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", typ, err)
		}
	}
	// Nothing that reaches an address of someone's own choosing.
	refused("webhook", adapter.Values{"webhook": "http://192.168.1.1"}, "can't be used")
	refused("apprise", adapter.Values{"token": "x"}, "can't be used")
	refused("addresses", adapter.Values{"to": "all@example.com"}, "can't be used")
	refused("ntfy", adapter.Values{"topic": "x", "url": "http://192.168.1.1"}, "need attention")
	refused("ntfy", adapter.Values{"topic": "x", "server": "elsewhere"}, "")
	refused("ntfy", adapter.Values{"topic": "bad"}, "doesn't allow this topic")

	ask := func(id string) {
		_, err := r.db.Exec("INSERT INTO requests(id,user_id,kind,tmdb_id,title,year,poster,get,status,created_at) VALUES(?,?,'movie',?,?,2010,'','','approved',1)", id, u.ID, len(id), "Film "+id)
		r.must(err)
		r.event(id, "boss", "request.approved", "Film "+id, "")
		r.after(3 * time.Minute)
	}
	to := func() (out []string) {
		for _, m := range r.own.take() {
			out = append(out, m.to)
		}
		slices.Sort(out)
		return
	}
	id = r.way(u, "", WayInput{Type: "ntfy", Values: adapter.Values{"topic": "mine"}})
	ask("A")
	if got := to(); !slices.Equal(got, []string{"ntfy|" + publicNtfy + "||mine"}) {
		t.Fatalf("%q", got)
	}
	if got := r.mail.take(); len(got) != 0 {
		t.Errorf("mail without an address: %+v", got)
	}

	// A person can use the server an admin connected, without ever seeing its address.
	own := r.connect("ntfy", adapter.Values{"url": "http://ntfy"})
	refused("ntfy", adapter.Values{"server": own}, "need attention") // the saved topic doesn't move to another server
	r.way(u, id, WayInput{Values: adapter.Values{"server": own, "topic": "kim"}})
	on, off := true, false
	r.way(u, id, WayInput{Enabled: &off})
	ask("BB")
	if got := to(); len(got) != 0 {
		t.Errorf("sent while off: %q", got)
	}
	r.way(u, id, WayInput{Enabled: &on})
	ask("CCC")
	if got := to(); !slices.Equal(got, []string{"ntfy|http://ntfy||kim"}) {
		t.Fatalf("%q", got)
	}
	m, err := r.Mine(ctx, u)
	r.must(err)
	if b, _ := json.Marshal(m); strings.Contains(string(b), "http://ntfy") || strings.Contains(string(b), `"kim"`) {
		t.Errorf("a key got out: %s", b)
	}
	if len(m.Ways) != 1 || m.Ways[0].Name != "Ntfy" || !m.Ways[0].Enabled || !slices.Equal(m.Ways[0].SecretsSet, []string{"topic"}) || m.Ways[0].SentAt == 0 {
		t.Errorf("%+v", m.Ways)
	}

	// What an admin disconnects stops working, and the person sees why.
	r.must(r.conn.Delete(ctx, "boss", own))
	ask("DDDD")
	m, err = r.Mine(ctx, u)
	r.must(err)
	if got := to(); len(got) != 0 || !strings.Contains(m.Ways[0].Trouble, "no longer connected") {
		t.Errorf("%q %+v", got, m.Ways[0])
	}
	refused("ntfy", adapter.Values{"server": own}, "need attention") // the topic it had was for the other server
	r.way(u, id, WayInput{Values: adapter.Values{"server": own, "topic": "again"}})
	r.after(2 * time.Hour)
	r.after(time.Minute)
	if got := to(); !slices.Equal(got, []string{"ntfy|" + publicNtfy + "||again"}) { // it waited
		t.Errorf("%q", got)
	}
	if err := r.TestMine(ctx, u, id); err != nil || len(to()) != 1 {
		t.Error(err)
	}

	// A second topic, with news of its own.
	name, none := " Family  phone ", Options{Events: []string{}, From: "22:00", To: "07:00", At: "09:00"}
	r.way(u, "", WayInput{Type: "ntfy", Name: &name, Values: adapter.Values{"topic": "family"}})
	r.way(u, id, WayInput{Options: &none})
	ask("EEEEE")
	if got := to(); !slices.Equal(got, []string{"ntfy|" + publicNtfy + "||family"}) {
		t.Errorf("%q", got)
	}
	m, err = r.Mine(ctx, u)
	r.must(err)
	if len(m.Ways) != 2 || m.Ways[1].Name != "Family phone" || len(m.Ways[0].Options.Events) != 0 {
		t.Errorf("%+v", m.Ways)
	}
	r.must(r.RemoveWay(ctx, u, id))
	if _, err := r.SaveWay(ctx, &auth.User{ID: "someone else"}, m.Ways[1].ID, WayInput{}); err == nil {
		t.Error("changed another person's service")
	}
}

// News that's still held back says where it's going and when, to those who may know.
func TestInboxWaits(t *testing.T) {
	r := setup(t)
	ctx := t.Context()
	boss, err := r.users.Setup(ctx, "boss", "long enough pass")
	r.must(err)
	fay, err := r.users.Create(ctx, "boss", "fay", "long enough pass", "full", auth.Details{})
	r.must(err)
	_, err = r.db.Exec("UPDATE users SET created_at=1")
	r.must(err)
	fay.Permissions = []auth.Permission{auth.ViewLibrary}
	boss.Permissions = []auth.Permission{auth.ViewLibrary, auth.ManageIntegrations}
	all := usual(shared)
	r.way(boss, "", WayInput{Type: "webhook", Values: adapter.Values{"webhook": "http://x"}, Options: &all})
	phone := "Family phone"
	hers := r.way(fay, "", WayInput{Type: "ntfy", Name: &phone, Values: adapter.Values{"topic": "fay"}})
	r.event("M1", events.System, "movie.linked", "Sintel", "x")
	r.must(r.Round(ctx))
	look := func(u *auth.User) []Wait {
		t.Helper()
		x, err := r.Inbox(ctx, u)
		r.must(err)
		if len(x.Items) != 1 {
			t.Fatalf("%+v", x.Items)
		}
		return x.Items[0].Waits
	}
	due := r.now.Add(2 * time.Minute).Unix()
	if w := look(boss); len(w) != 1 || w[0].At != due || w[0].Name == "" {
		t.Errorf("%+v, want %d", w, due)
	}
	if w := look(fay); len(w) != 0 {
		t.Errorf("fay sees what the boss gets: %+v", w)
	}
	_, err = r.db.Exec("UPDATE notices SET user_id=?,way=?", fay.ID, hers)
	r.must(err)
	if w := look(fay); len(w) != 1 || w[0].Name != "Family phone" {
		t.Errorf("%+v", w)
	}
	if w := look(boss); len(w) != 0 {
		t.Errorf("the boss sees what fay gets: %+v", w)
	}
}

func TestInbox(t *testing.T) {
	r := setup(t)
	ctx := t.Context()
	boss, err := r.users.Setup(ctx, "boss", "long enough pass")
	r.must(err)
	sam, err := r.users.Create(ctx, "boss", "sam", "long enough pass", "limited", auth.Details{})
	r.must(err)
	_, err = r.db.Exec("UPDATE users SET created_at=1")
	r.must(err)
	sam.Permissions = []auth.Permission{auth.ViewLibrary, auth.CreateRequests}
	boss.Permissions = append([]auth.Permission{auth.ManageLibrary, auth.ManageIntegrations, auth.ApproveRequests}, sam.Permissions...)
	// Everything is listed, even with nothing connected and nothing chosen.
	o := usual(nil)
	r.way(sam, email, WayInput{Options: &o})
	_, err = r.db.Exec("INSERT INTO requests(id,user_id,kind,tmdb_id,title,year,poster,get,status,title_id,created_at) VALUES('R',?,'movie',1,'Sintel',2010,'','','approved','M1',1)", sam.ID)
	r.must(err)
	r.event("M1", events.System, "movie.linked", "Sintel", "x")
	r.event("M2", events.System, "movie.upgraded", "Elf", "x")
	r.must(r.Round(ctx))
	titles := func(u *auth.User, unread int) []News {
		t.Helper()
		x, err := r.Inbox(ctx, u)
		r.must(err)
		if n, err := r.Unread(ctx, u); err != nil || n != unread {
			t.Errorf("%s: %d unread, %v", u.Username, n, err)
		}
		return x.Items
	}
	his := titles(sam, 1) // his own, not the library's copy of it, and no upgrades
	if len(his) != 1 || his[0].Kind != "mine_ready" || his[0].Read || his[0].Link != "/movies/M1" {
		t.Fatalf("%+v", his)
	}
	// Everyone's own choice comes before the default, which leaves out upgrades.
	if x := titles(boss, 1); len(x) != 1 || x[0].Kind != "ready" {
		t.Fatalf("%+v", x)
	}
	r.must(r.SavePageDefault(ctx, "boss", []string{"upgraded"}))
	if x := titles(boss, 1); len(x) != 1 || x[0].Kind != "upgraded" {
		t.Fatalf("%+v", x)
	}
	r.must(r.SavePage(ctx, boss, []string{}))
	titles(boss, 0)
	if p, err := r.Page(ctx, boss); err != nil || !p.Own || len(p.Events) != 0 {
		t.Error(p, err)
	}
	if r.SavePage(ctx, sam, []string{"service_down"}) == nil {
		t.Error("sam chose news that isn't for him")
	}
	r.must(r.SavePage(ctx, boss, nil))
	r.must(r.SavePageDefault(ctx, "boss", []string{"mine_ready", "ready", "upgraded"}))
	all := titles(boss, 2)
	if len(all) != 2 || all[0].Kind != "upgraded" || all[1].Kind != "ready" {
		t.Fatalf("%+v", all)
	}
	r.must(r.MarkRead(ctx, sam, []int64{his[0].ID, all[0].ID, all[1].ID, 999}))
	if x := titles(sam, 0); !x[0].Read {
		t.Error("still unread")
	}
	titles(boss, 2) // each person reads for themselves
	r.must(r.MarkRead(ctx, boss, []int64{all[0].ID}))
	titles(boss, 1)
	_, err = r.db.Exec("UPDATE users SET created_at=? WHERE id=?", r.now.Unix()+5, sam.ID)
	r.must(err)
	if len(titles(sam, 0)) != 0 {
		t.Error("news from before he joined")
	}
	r.now = r.now.Add(100 * 24 * time.Hour)
	r.must(r.Prune(ctx))
	if len(titles(boss, 0)) != 0 {
		t.Error("old news stays")
	}
}

func TestNamesWhoDidIt(t *testing.T) {
	r := setup(t)
	ctx := t.Context()
	boss, err := r.users.Setup(ctx, "boss", "long enough pass")
	r.must(err)
	sam, err := r.users.Create(ctx, "boss", "sam", "long enough pass", "limited", auth.Details{Name: "Sam Example"})
	r.must(err)
	r.must(r.Round(ctx))
	_, err = r.db.Exec("DELETE FROM news; UPDATE users SET created_at=1")
	r.must(err)
	boss.Permissions = nil
	for _, k := range slices.Concat(shared, personal) {
		boss.Permissions = append(boss.Permissions, k.need)
	}
	sam.Permissions = []auth.Permission{auth.ViewLibrary, auth.CreateRequests}
	_, err = r.db.Exec("INSERT INTO requests(id,user_id,kind,tmdb_id,title,year,poster,get,status,title_id,created_at) VALUES('R',?,'movie',1,'Elf',2003,'','','approved','M2',1)", sam.ID)
	r.must(err)
	for _, e := range [][5]string{
		{"", "sam", "user.signed_in", "", ""},
		{"", "boss", "user.password_reset", "sam", ""},
		{"", "sam", "user.password_changed", "sam", ""},
		{"M1", "boss", "movie.added", "Sintel", ""},
		{"M1", events.System, "movie.linked", "Sintel", "x"},
		{"M2", events.System, "movie.linked", "Elf", "x"},
		{"M1", "boss", "movie.removed", "Sintel", ""},
		{"R9", "sam", "request.withdrawn", "Up", ""},
		{"", "boss", "integration.removed", "TorBox", ""},
		{"M2", events.System, "movie.switched", "Elf", "x"},
		{"S1", events.System, "show.trimmed", "24", "x"},
	} {
		r.event(e[0], e[1], e[2], e[3], e[4])
	}
	r.must(r.Round(ctx))
	x, err := r.Inbox(ctx, boss)
	r.must(err)
	var got []string
	for _, n := range slices.Backward(x.Items) {
		if own := strings.HasPrefix(n.Title, "boss "); n.Read != own {
			t.Errorf("%s: read is %v", n.Title, n.Read)
		}
		got = append(got, strings.Trim(n.Title+" / "+n.By, " /"))
	}
	want := []string{"Sam Example signed in", "boss set a new password for Sam Example", "Sam Example changed their password", "boss added Sintel",
		"Sintel is ready to watch / Added by boss", "Elf is ready to watch / Requested by Sam Example", "boss removed Sintel",
		"Sam Example took back a request for Up", "boss removed the service TorBox", "Elf switched to its backup copy / Switched by Cachearr"}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	x, err = r.Inbox(ctx, sam)
	r.must(err)
	for _, n := range x.Items {
		if n.By != "" {
			t.Errorf("sam sees %s: %s", n.Title, n.By)
		}
	}
	if len(x.Items) != 2 { // what's ready, once as his own
		t.Errorf("%+v", x.Items)
	}
	m := compose([]notice{{title: "Elf is ready", text: "x", by: "Added by Sam"}}, "", r.now)
	if m.Text != "x\nAdded by Sam." {
		t.Errorf("%q", m.Text)
	}
	m = compose([]notice{{title: "Elf is ready", by: "Added by Sam"}, {title: "Up is ready"}}, "", r.now)
	if m.Text != "• Elf is ready, added by Sam\n• Up is ready" {
		t.Errorf("%q", m.Text)
	}
}

// What sent the same news for everybody becomes an admin's own, and works as before.
func TestAdopt(t *testing.T) {
	r := setup(t)
	ctx := t.Context()
	boss, err := r.users.Setup(ctx, "boss", "long enough pass")
	r.must(err)
	boss.Permissions = []auth.Permission{auth.ViewLibrary, auth.ManageLibrary, auth.ManageIntegrations, auth.ManageSystem}
	old := func(id, typ, settings, secrets string) {
		_, err := r.db.Exec("INSERT INTO integrations(id,kind,type,name,settings,secrets,created_at) VALUES(?,'notifier',?,?,?,?,1)", id, typ, "Old "+id, settings, r.box.Seal([]byte(secrets), id))
		r.must(err)
	}
	old("W", "webhook", "{}", `{"webhook":"http://x","authorization":"k"}`)
	old("P", "ntfy", `{"url":"https://ntfy.sh"}`, `{"topic":"public"}`)
	old("N", "ntfy", `{"url":"http://ntfy"}`, `{"topic":"house","token":"t"}`)
	old("E", "email", `{"to":"a@example.com, b@example.com","host":"mail"}`, `{"password":"p"}`)
	_, err = r.db.Exec("INSERT INTO channels(integration_id,options) VALUES('N','{\"events\":[\"paused\"],\"from\":\"22:00\",\"to\":\"07:00\",\"at\":\"09:00\"}')")
	r.must(err)
	_, err = r.db.Exec("INSERT INTO notices(integration_id,kind,title,text,link,at,send_at) VALUES('W','ready','Waited','','/',1,1)")
	r.must(err)
	r.must(r.Adopt(ctx))
	r.must(r.Adopt(ctx)) // the second time there's nothing to do
	m, err := r.Mine(ctx, boss)
	r.must(err)
	if len(m.Ways) != 4 || m.Ways[3].Name != "Old W" || m.Ways[3].Waiting != 1 || len(m.Ways[3].Options.Events) < 3 || !slices.Equal(m.Ways[1].Options.Events, []string{"paused"}) || m.Ways[1].Settings["server"] != "N" {
		t.Fatalf("%+v", m.Ways)
	}
	left, err := r.conn.List(ctx)
	r.must(err)
	if len(left) != 2 || left[0].Settings["to"] != "" || left[1].Settings["to"] != "" {
		t.Errorf("%+v", left)
	}
	_, err = r.db.Exec("DELETE FROM notices")
	r.must(err)
	r.event("", events.System, "health.paused", "", "9 of 10 files failed within an hour.")
	r.after(3 * time.Minute)
	if got := r.chat.take(); len(got) != 1 {
		t.Errorf("webhook: %+v", got)
	}
	if got := r.mail.take(); len(got) != 1 || got[0].to != "a@example.com, b@example.com" {
		t.Errorf("mail: %+v", got)
	}
	var to []string
	for _, x := range r.own.take() {
		to = append(to, x.to)
	}
	slices.Sort(to)
	if !slices.Equal(to, []string{"ntfy|http://ntfy|t|house", "ntfy|https://ntfy.sh||public"}) {
		t.Errorf("%q", to)
	}
}

// Someone whose role shrinks doesn't get what was still waiting for them.
func TestRoleAtSending(t *testing.T) {
	r := setup(t)
	ctx := t.Context()
	boss, err := r.users.Setup(ctx, "boss", "long enough pass")
	r.must(err)
	kim, err := r.users.Create(ctx, "boss", "kim", "long enough pass", "admin", auth.Details{})
	r.must(err)
	kim.Permissions = []auth.Permission{auth.ViewLibrary, auth.ManageLibrary, auth.ManageIntegrations}
	o := usual(shared)
	o.Events = []string{"ready", "service_down"}
	r.way(kim, "", WayInput{Type: "ntfy", Values: adapter.Values{"topic": "kim"}, Options: &o})
	r.way(kim, "", WayInput{Type: "webhook", Values: adapter.Values{"webhook": "http://x"}, Options: &o})
	r.event("S1", events.System, "show.linked", "Open Show", "S01E01: secret.release")
	r.event("", events.System, "integration.health_error", "Decypharr", "Couldn't reach Decypharr.")
	r.must(r.Round(ctx))
	_, err = r.db.Exec("UPDATE users SET role_id='limited' WHERE id=?", kim.ID)
	r.must(err)
	r.after(3 * time.Minute)
	got := r.own.take()
	if len(got) != 1 || !strings.Contains(got[0].Title, "Open Show") || strings.Contains(got[0].Text, "secret") || strings.Contains(got[0].Text, "Decypharr") {
		t.Errorf("%+v", got)
	}
	if got := r.chat.take(); len(got) != 0 {
		t.Errorf("the webhook still works: %+v", got)
	}
	_ = boss
}
