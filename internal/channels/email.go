package channels

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

func registerEmail(r *adapter.Registry) {
	r.Register(adapter.Definition{Kind: adapter.Notifier, Type: "email", Name: "Email", Description: "Sends email through your mail provider. People can also get news about their own requests at their own address.",
		Fields: []adapter.Field{
			{Key: "host", Label: "Mail server", Type: adapter.Text, Required: true, Address: true, Help: "The outgoing (SMTP) server, such as smtp.example.com."},
			{Key: "port", Label: "Port", Type: adapter.Number, Required: true, Address: true, Default: "587", Help: "Usually 587 for STARTTLS or 465 for TLS."},
			{Key: "security", Label: "Encryption", Type: adapter.Select, Required: true, Address: true, Default: "starttls", Options: []adapter.Option{{Value: "starttls", Label: "STARTTLS"}, {Value: "tls", Label: "TLS"}, {Value: "none", Label: "None, for a server on your own network"}}},
			{Key: "username", Label: "Username", Type: adapter.Text, Help: "Leave empty if the server doesn't ask for one."},
			{Key: "password", Label: "Password", Type: adapter.Secret, Help: "Gmail and some others need an app password here."},
			{Key: "from", Label: "From", Type: adapter.Text, Required: true, Help: "The address messages come from."},
			{Key: "to", Label: "Send everything to", Type: adapter.Text, Help: "Optional. Addresses separated by commas. They get the events chosen under What it sends."},
		},
		New: func(v adapter.Values) (adapter.Service, error) { return &email{v: v}, nil }})
}

type email struct {
	v     adapter.Values
	roots *tls.Config // for tests
}

func (e *email) Shared() bool { return strings.TrimSpace(e.v["to"]) != "" }

func (e *email) addresses() (from *mail.Address, to []*mail.Address, h adapter.Health, bad bool) {
	from, err := mail.ParseAddress(e.v["from"])
	if err != nil {
		return nil, nil, remote.Failed("The From address isn't an email address.", "Enter a full address, such as cachearr@example.com."), true
	}
	if e.Shared() {
		if to, err = mail.ParseAddressList(e.v["to"]); err != nil {
			return nil, nil, remote.Failed("One of the addresses to send to isn't an email address.", "Separate addresses with commas."), true
		}
	}
	return from, to, adapter.Health{}, false
}

type step struct {
	message, fix string
}

func (s *step) Error() string { return s.message }

// connect signs in to the mail server. The session ends with the context.
func (e *email) connect(ctx context.Context) (*smtp.Client, error) {
	host := e.v["host"]
	d := net.Dialer{Timeout: 15 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, e.v["port"]))
	if err != nil {
		return nil, &step{"Couldn't reach the mail server.", "Check the server's name and port."}
	}
	until := time.Now().Add(30 * time.Second)
	if t, ok := ctx.Deadline(); ok && t.Before(until) {
		until = t
	}
	conn.SetDeadline(until)
	conf := &tls.Config{ServerName: host}
	if e.roots != nil {
		conf.RootCAs = e.roots.RootCAs
	}
	if e.v["security"] == "tls" {
		conn = tls.Client(conn, conf)
	}
	secure := &step{"The encrypted connection to the mail server didn't work.", "Check the port and the encryption. Port 465 usually needs TLS, and 587 STARTTLS."}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return nil, secure
	}
	fail := func(err error) (*smtp.Client, error) { c.Close(); return nil, err }
	if e.v["security"] == "starttls" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return fail(&step{"The mail server doesn't offer STARTTLS.", "Try TLS on port 465."})
		}
		if c.StartTLS(conf) != nil {
			return fail(secure)
		}
	}
	if e.v["username"] == "" {
		return c, nil
	}
	if e.v["security"] == "none" {
		if a, _ := conn.RemoteAddr().(*net.TCPAddr); a == nil || !a.IP.IsPrivate() && !a.IP.IsLoopback() {
			return fail(&step{"The password would travel over the internet without encryption.", "Choose TLS or STARTTLS."})
		}
	}
	_, ways := c.Extension("AUTH")
	var how smtp.Auth = &signIn{e.v["username"], e.v["password"], false}
	if w := " " + strings.ToUpper(ways) + " "; !strings.Contains(w, " PLAIN ") && strings.Contains(w, " LOGIN ") {
		how = &signIn{e.v["username"], e.v["password"], true}
	}
	if err := c.Auth(how); err != nil {
		return fail(&step{"The mail server didn't accept the username and password.", "Many providers need an app password instead of your usual one."})
	}
	return c, nil
}

// signIn does PLAIN, or the older LOGIN that some servers insist on. Whether the connection is safe
// for a password has been decided by then.
type signIn struct {
	user, pass string
	login      bool
}

func (a *signIn) Start(*smtp.ServerInfo) (string, []byte, error) {
	if a.login {
		return "LOGIN", nil, nil
	}
	return "PLAIN", []byte("\x00" + a.user + "\x00" + a.pass), nil
}

func (a *signIn) Next(ask []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	if a.login {
		switch q := strings.ToLower(string(ask)); {
		case strings.Contains(q, "user"):
			return []byte(a.user), nil
		case strings.Contains(q, "pass"):
			return []byte(a.pass), nil
		}
	}
	return nil, errors.New("unexpected question")
}

func (e *email) Check(ctx context.Context) adapter.Health {
	_, to, h, bad := e.addresses()
	if bad {
		return h
	}
	c, err := e.connect(ctx)
	if s, ok := err.(*step); ok {
		return remote.Failed(s.message, s.fix)
	}
	defer c.Close()
	c.Quit()
	return connected(adapter.Detail{Label: "Shared addresses", Value: fmt.Sprint(len(to))})
}

func (e *email) Send(ctx context.Context, m adapter.Message) error {
	from, to, h, bad := e.addresses()
	if bad {
		return &remote.Outage{Message: h.Message}
	}
	if len(to) == 0 {
		return &remote.Outage{Message: "This service has no address of its own to send to. Add one under Send everything to."}
	}
	return e.send(ctx, from, to, m)
}

func (e *email) SendTo(ctx context.Context, address string, m adapter.Message) error {
	from, _, h, bad := e.addresses()
	to, err := mail.ParseAddress(address)
	if bad || err != nil {
		return &remote.Outage{Message: h.Message}
	}
	return e.send(ctx, from, []*mail.Address{to}, m)
}

func (e *email) send(ctx context.Context, from *mail.Address, to []*mail.Address, m adapter.Message) error {
	c, err := e.connect(ctx)
	if err != nil {
		return &remote.Outage{Message: err.Error()}
	}
	defer c.Close()
	refused := func(what string, err error) error {
		var p *textproto.Error
		if errors.As(err, &p) {
			return &remote.Outage{Message: fmt.Sprintf("The mail server didn't accept %s (error %d).", what, p.Code)}
		}
		return &remote.Outage{Message: "The connection to the mail server was lost."}
	}
	if err := c.Mail(from.Address); err != nil {
		return refused("the From address", err)
	}
	for _, a := range to {
		if err := c.Rcpt(a.Address); err != nil {
			return refused("an address to send to", err)
		}
	}
	w, err := c.Data()
	if err == nil {
		_, err = w.Write(letter(from, to, m))
		err = errors.Join(err, w.Close())
	}
	if err != nil {
		return refused("the message", err)
	}
	c.Quit() // it's been accepted by now
	return nil
}

func letter(from *mail.Address, to []*mail.Address, m adapter.Message) []byte {
	var b bytes.Buffer
	list := make([]string, len(to))
	for n, a := range to {
		list[n] = a.String()
	}
	_, domain, _ := strings.Cut(from.Address, "@")
	head := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	head("From", from.String())
	head("To", strings.Join(list, ", "))
	head("Subject", mime.QEncoding.Encode("utf-8", strings.Join(strings.Fields(cut(m.Title, 200)), " ")))
	head("Date", m.At.Format(time.RFC1123Z))
	head("Message-ID", "<"+rand.Text()+"@"+domain+">")
	head("Auto-Submitted", "auto-generated")
	head("MIME-Version", "1.0")
	head("Content-Type", "text/plain; charset=utf-8")
	head("Content-Transfer-Encoding", "quoted-printable")
	b.WriteString("\r\n")
	text := m.Text
	if text == "" {
		text = m.Title
	}
	if m.Link != "" {
		text += "\n\n" + m.Link
	}
	q := quotedprintable.NewWriter(&b)
	q.Write([]byte(text + "\n")) // memory can't fail
	q.Close()
	return b.Bytes()
}
