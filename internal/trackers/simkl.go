package trackers

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

// Simkl is the one people sign in to with a code instead of a key.
const Simkl = "simkl"

// simklID is Cachearr's registration with Simkl. It isn't a secret: every copy of Cachearr uses the same one.
// Without it, Simkl isn't offered.
const simklID = "27ce05acc9d575b98e1090e11ad478c2cd60e3b2c46079718d2ae41537a217b0"

func simklApp(dev map[string]string) string {
	if dev[Simkl] != "" {
		return "development"
	}
	return simklID
}

func itoa(n int) string { return strconv.Itoa(n) }

type simkl struct {
	base
	c      *remote.Client
	app    string
	values adapter.Values
	rest   time.Time
}

// Rest is when to go on, once Simkl has had enough for now.
func (s *simkl) Rest() time.Time { return s.rest }

func newSimkl(dev map[string]string, app string, v adapter.Values) *simkl {
	at := "https://api.simkl.com"
	if dev[Simkl] != "" {
		at = dev[Simkl]
	}
	s := &simkl{app: app, values: maps.Clone(v)}
	s.c = remote.New("Simkl", at, false, func(r *http.Request) {
		if t := s.values["access"]; t != "" && r.URL.Path != "/oauth2/token" {
			r.Header.Set("Authorization", "Bearer "+t)
		}
	})
	s.c.HTTP.Transport = &paced{http.DefaultTransport, func(t time.Time) { s.rest = t }}
	return s
}

// Code is what someone enters on Simkl to connect.
type Code struct {
	Code  string // for Cachearr, to ask how it's going
	User  string // for the person
	Link  string
	Ends  time.Duration
	Every time.Duration
}

// Coder is a tracker that connects with a code.
type Coder interface {
	Ask(ctx context.Context) (*Code, error)
	// Poll returns what to save once the person agreed, or nil while they haven't. Slower asks to be asked less often.
	Poll(ctx context.Context, code string) (v adapter.Values, slower bool, _ error)
}

func (s *simkl) Ask(ctx context.Context) (*Code, error) {
	var r struct {
		Device  string `json:"device_code"`
		User    string `json:"user_code"`
		Link    string `json:"verification_uri_complete"`
		Page    string `json:"verification_uri"`
		Expires int64  `json:"expires_in"`
		Every   int64  `json:"interval"`
	}
	status, err := s.c.JSON(ctx, "POST", "/oauth2/device", url.Values{"client_id": {s.app}, "scope": {"media:read media:write"}}, &r)
	if err := s.c.Need(status, err); err != nil {
		return nil, err
	}
	link := r.Link
	if link == "" {
		link = r.Page
	}
	if u, err := url.Parse(link); err != nil || u.Scheme != "https" || r.Device == "" {
		return nil, &remote.Outage{Message: "Simkl sent a reply Cachearr doesn't understand."}
	}
	return &Code{r.Device, r.User, link, time.Duration(max(r.Expires, 60)) * time.Second, time.Duration(max(r.Every, 5)) * time.Second}, nil
}

type tokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Expires int64  `json:"expires_in"`
	Error   string `json:"error"`
}

func (t tokens) values(old adapter.Values) adapter.Values {
	v := adapter.Values{"access": t.Access, "refresh": t.Refresh, "until": strconv.FormatInt(time.Now().Unix()+t.Expires, 10)}
	if t.Refresh == "" {
		v["refresh"] = old["refresh"]
	}
	return v
}

func (s *simkl) Poll(ctx context.Context, code string) (adapter.Values, bool, error) {
	var t tokens
	status, err := s.c.JSON(ctx, "POST", "/oauth2/token", url.Values{"client_id": {s.app}, "device_code": {code}, "grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}}, &t)
	switch {
	case t.Error == "authorization_pending":
		return nil, false, nil
	case t.Error == "slow_down":
		return nil, true, nil
	case t.Error == "expired_token" || t.Error == "access_denied" || t.Error == "invalid_grant":
		return nil, false, &remote.Outage{Message: "The code is no longer valid. Get a new one."}
	}
	if err := s.c.Need(status, err); err != nil {
		return nil, false, err
	}
	if t.Access == "" {
		return nil, false, &remote.Outage{Message: "Simkl sent a reply Cachearr doesn't understand."}
	}
	return t.values(nil), false, nil
}

var again = &remote.Outage{Message: "Simkl no longer lets Cachearr in. Connect it again."}

// fresh renews the access a day before it ends.
func (s *simkl) fresh(ctx context.Context, now bool) error {
	until, _ := strconv.ParseInt(s.values["until"], 10, 64)
	if !now && time.Now().Unix() < until-24*3600 {
		return nil
	}
	var t tokens
	status, err := s.c.JSON(ctx, "POST", "/oauth2/token", url.Values{"client_id": {s.app}, "refresh_token": {s.values["refresh"]}, "grant_type": {"refresh_token"}}, &t)
	if t.Error == "invalid_grant" || status == http.StatusUnauthorized {
		return again
	}
	if err := s.c.Need(status, err); err != nil {
		return err
	}
	if t.Access == "" {
		return again
	}
	s.values = t.values(s.values)
	s.renewed = s.values
	return nil
}

func (s *simkl) call(ctx context.Context, path string, body, out any) error {
	if err := s.fresh(ctx, false); err != nil {
		return err
	}
	q := "?" + url.Values{"client_id": {s.app}, "app-name": {"cachearr"}, "app-version": {"1"}}.Encode()
	status, err := s.c.JSON(ctx, "POST", path+q, body, out)
	if status == http.StatusUnauthorized && s.renewed == nil {
		if err := s.fresh(ctx, true); err != nil {
			return err
		}
		status, err = s.c.JSON(ctx, "POST", path+q, body, out)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return again
	}
	return s.c.Need(status, err)
}

func (s *simkl) Check(ctx context.Context) adapter.Health { return check(ctx, s) }

func (s *simkl) Account(ctx context.Context) (string, error) {
	var r struct {
		User struct {
			Name string `json:"name"`
		} `json:"user"`
	}
	err := s.call(ctx, "/users/settings", struct{}{}, &r)
	return r.User.Name, err
}

func (s *simkl) Send(ctx context.Context, list []adapter.Seen) ([]error, error) {
	var r struct {
		Missing history `json:"not_found"`
	}
	if err := s.call(ctx, "/sync/history", bundle(list, true), &r); err != nil {
		return nil, err
	}
	return r.Missing.answers(s.c.Name, list), nil
}
