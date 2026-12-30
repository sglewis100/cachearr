// Package remote is the small HTTP client every outside service uses. Its errors never carry
// addresses or keys, because they end up in logs and on pages.
package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"cachearr/internal/adapter"
)

type Client struct {
	Name  string
	Base  string
	Local bool // runs on the user's own network, which changes the advice given
	Auth  func(*http.Request)
	HTTP  *http.Client
	Texts bool // its texts are meant for web pages, with codes such as &amp; in them
}

func New(name, base string, local bool, auth func(*http.Request)) *Client {
	return &Client{Name: name, Base: strings.TrimRight(base, "/"), Local: local, Auth: auth, HTTP: &http.Client{Timeout: 20 * time.Second,
		// Keys travel with the request; never follow a redirect with one.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func Bearer(key string) func(*http.Request) {
	return func(r *http.Request) {
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
	}
}

// Header sends the key in a header of its own.
func Header(name, key string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set(name, key) }
}

var ErrNotJSON = errors.New("reply was not JSON")

// ErrHost means the service only answers to other host names.
var ErrHost = errors.New("this name isn't on the list of allowed hosts")

// Form is a body sent as multipart fields.
type Form map[string]string

// Upload is a form with a file.
type Upload struct {
	Form  Form
	Name  string
	File  []byte
	Field string // what the file is called in the form, "file" if empty
}

// Raw sends a request and returns the reply, up to limit bytes.
func (c *Client) Raw(ctx context.Context, method, path string, body any, limit int64) (*http.Response, []byte, error) {
	var r io.Reader
	ctype := ""
	switch b := body.(type) {
	case nil:
	case url.Values: // as a web form sends them
		r, ctype = strings.NewReader(b.Encode()), "application/x-www-form-urlencoded"
	case Form:
		var buf bytes.Buffer
		ctype = writeForm(&buf, b)
		r = &buf
	case Upload:
		var buf bytes.Buffer
		ctype = writeUpload(&buf, b)
		r = &buf
	default:
		x, err := json.Marshal(b)
		if err != nil {
			return nil, nil, err
		}
		r, ctype = bytes.NewReader(x), "application/json"
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, r)
	if err != nil {
		return nil, nil, errors.New("the address isn't valid")
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	req.Header.Set("User-Agent", "Cachearr")
	if c.Auth != nil {
		c.Auth(req)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, nil, clean(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = errors.New("the reply was too large")
	}
	return res, b, clean(err)
}

// JSON sends a request and decodes the reply into out, whatever the status code.
func (c *Client) JSON(ctx context.Context, method, path string, body, out any) (int, error) {
	res, b, err := c.Raw(ctx, method, path, body, 32<<20)
	if err != nil {
		if res != nil {
			return res.StatusCode, err
		}
		return 0, err
	}
	if out == nil || res.StatusCode == http.StatusNoContent {
		return res.StatusCode, nil
	}
	if c.Texts {
		b = plain(b)
	}
	if json.Unmarshal(b, out) != nil {
		if res.StatusCode == http.StatusBadRequest && refusesName(b) {
			return res.StatusCode, ErrHost
		}
		return res.StatusCode, ErrNotJSON
	}
	return res.StatusCode, nil
}

// A code needs its semicolon: "AT&T" and "Law &order" are written that way on purpose.
var code = regexp.MustCompile(`(?:&|\\u0026)(#[0-9]+|#[xX][0-9a-fA-F]+|[a-zA-Z][a-zA-Z0-9]*);`)

// plain turns the codes for characters in a JSON reply into the characters themselves.
func plain(b []byte) []byte {
	return code.ReplaceAllFunc(b, func(m []byte) []byte {
		was := string(m)
		if m[0] == '\\' {
			was = "&" + was[len(`\u0026`):]
		}
		is := html.UnescapeString(was)
		if is == was {
			return m
		}
		q, _ := json.Marshal(is)
		return q[1 : len(q)-1]
	})
}

// refusesName recognizes how Prowlarr and Bazarr answer a host name that isn't on their list.
func refusesName(b []byte) bool {
	b = bytes.ToLower(b)
	return bytes.Contains(b, []byte("invalid hostname")) || bytes.Contains(b, []byte("host not allowed"))
}

// clean drops the address that Go puts in its errors: it can contain a key.
func clean(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}

func Failed(msg, fix string) adapter.Health {
	return adapter.Health{State: adapter.Failed, Message: msg, Fix: fix}
}

func (c *Client) BadKey() adapter.Health {
	where := "from your " + c.Name + " account"
	if c.Local {
		where = "from " + c.Name + "'s settings"
	}
	return Failed(c.Name+" didn't accept the API key.", "Copy the key again "+where+" and save it here.")
}

// Problem explains a failed call. It returns false when the reply is usable.
func (c *Client) Problem(status int, err error) (adapter.Health, bool) {
	check, block := "Check this server's internet connection, then test again.", "Something between Cachearr and "+c.Name+" may be blocking it, such as a VPN or proxy."
	if c.Local {
		check, block = "Check the address, and that "+c.Name+" is running and on the same Docker network.", "Check that the address belongs to "+c.Name+"."
	}
	var ne net.Error
	switch {
	case status == http.StatusUnauthorized:
		return c.BadKey(), true
	case status == http.StatusTooManyRequests:
		return adapter.Health{State: adapter.Warning, Message: c.Name + " is limiting requests right now.", Fix: "Wait a few minutes. Cachearr will check again by itself."}, true
	case status >= 500:
		return Failed(fmt.Sprintf("%s is having problems (error %d).", c.Name, status), "Nothing to change here. Cachearr will check again by itself."), true
	case errors.Is(err, ErrHost):
		name := "the name in the address above"
		if u, err := url.Parse(c.Base); err == nil {
			name = u.Hostname()
		}
		return Failed(c.Name+" doesn't accept the name in this address.", "In "+c.Name+", open Settings, then General, and add "+name+" to the allowed hosts. Then restart "+c.Name+"."), true
	case errors.Is(err, ErrNotJSON):
		return Failed(c.Name+" sent a reply Cachearr doesn't understand.", block), true
	case errors.As(err, &ne) && ne.Timeout():
		return Failed(c.Name+" took too long to answer.", check), true
	case err != nil:
		return Failed("Couldn't reach "+c.Name+".", check), true
	}
	return adapter.Health{}, false
}

// Outage means a service couldn't do its job, which says nothing about the title or release.
type Outage struct {
	Message string
	Late    bool // it's on its way, so anything else can go on meanwhile
}

func (o *Outage) Error() string { return o.Message }

// Need turns anything but a plain success into an Outage.
func (c *Client) Need(status int, err error) error {
	if h, bad := c.Problem(status, err); bad {
		return &Outage{Message: h.Message}
	}
	if status < 200 || status > 299 {
		return &Outage{Message: fmt.Sprintf("%s refused the request (error %d).", c.Name, status)}
	}
	return nil
}
