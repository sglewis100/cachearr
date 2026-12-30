package channels

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cachearr/internal/adapter"
)

var message = adapter.Message{Title: "Sintel <is> ready", Text: "Go & watch", Link: "https://c.example/movies/1", Events: []string{"ready"}, At: time.Unix(1_800_000_000, 0)}

func open(t *testing.T, typ string, v adapter.Values) adapter.NotifierService {
	t.Helper()
	reg := adapter.NewRegistry()
	Own(reg)
	return with(t, reg, typ, v).(adapter.NotifierService)
}

func with(t *testing.T, reg *adapter.Registry, typ string, v adapter.Values) adapter.Service {
	t.Helper()
	d, ok := reg.Get(typ)
	if !ok {
		t.Fatal("no", typ)
	}
	v, bad := d.Validate(v)
	if len(bad) > 0 {
		t.Fatal(typ, bad)
	}
	s, err := d.New(v)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func mailbox(t *testing.T, v adapter.Values) *email {
	reg := adapter.NewRegistry()
	Register(reg)
	return with(t, reg, "email", v).(*email)
}

func TestChannels(t *testing.T) {
	var got struct{ method, path, body, key string }
	status, reply := 200, `{"ok":true,"status":1,"success":true,"health":"green","name":"Hook","result":{"title":"Home"}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got.method, got.path, got.body = r.Method, r.URL.Path, string(b)
		got.key = r.Header.Get("Authorization")
		w.WriteHeader(status)
		if r.URL.Path == "/status" {
			io.WriteString(w, "OK")
			return
		}
		io.WriteString(w, reply)
	}))
	defer srv.Close()
	for _, c := range []struct {
		typ        string
		v          adapter.Values
		path, body string
		key        string
	}{
		{"webhook", adapter.Values{"webhook": srv.URL + "/hook", "authorization": "Bearer abc"}, "/hook", `"events":["ready"]`, "Bearer abc"},
		{"ntfy", adapter.Values{"url": srv.URL, "topic": "my-topic", "token": "t"}, "/", `"topic":"my-topic"`, "Bearer t"},
		{"apprise", adapter.Values{"url": srv.URL, "key": "home", "tag": "tv"}, "/notify/home", `"tag":"tv"`, ""},
	} {
		t.Run(c.typ, func(t *testing.T) {
			s := open(t, c.typ, c.v)
			got.method = ""
			if h := s.Check(t.Context()); h.State != adapter.OK {
				t.Errorf("%+v", h)
			}
			if err := s.Send(t.Context(), message); err != nil {
				t.Fatal(err)
			}
			if got.method != "POST" || got.path != c.path || !strings.Contains(got.body, c.body) || !strings.Contains(got.body, "c.example/movies/1") || got.key != c.key {
				t.Errorf("%+v", got)
			}
			status = 500
			defer func() { status = 200 }()
			if err := s.Send(t.Context(), message); err == nil || strings.Contains(err.Error(), srv.URL) {
				t.Error(err)
			}
		})
	}
}

func TestBadAddresses(t *testing.T) {
	for _, address := range []string{"ftp://x/y", "example.com/hook", "https://"} {
		s := open(t, "webhook", adapter.Values{"webhook": address})
		if h := s.Check(t.Context()); h.State != adapter.Failed {
			t.Error(address, h)
		}
		if s.Send(t.Context(), message) == nil {
			t.Error("sent to", address)
		}
	}
	if got := cut(strings.Repeat("é", 100), 20); len(got) > 20 || !strings.HasSuffix(got, "é…") {
		t.Error(got)
	}
}

// post is a mail server that takes one letter per connection.
func post(t *testing.T, conf *tls.Config, implicit bool, ways string) (string, chan string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	got := make(chan string, 10)
	serve := func(c net.Conn) {
		defer c.Close()
		if implicit {
			c = tls.Server(c, conf)
		}
		r := bufio.NewReader(c)
		say := func(s string) { fmt.Fprintf(c, "%s\r\n", s) }
		plain := func(s string) string { b, _ := base64.StdEncoding.DecodeString(s); return string(b) }
		say("220 test")
		log := ""
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimSpace(line)
			switch verb := strings.ToUpper(strings.SplitN(line, " ", 2)[0]); verb {
			case "EHLO":
				say("250-hello")
				if conf != nil && !implicit {
					say("250-STARTTLS")
				}
				say("250 AUTH " + ways)
			case "STARTTLS":
				say("220 go")
				c = tls.Server(c, conf)
				r = bufio.NewReader(c)
			case "AUTH":
				if f := strings.Fields(line); f[1] == "PLAIN" {
					log += "auth " + strings.ReplaceAll(plain(f[2]), "\x00", "|") + "\n"
				} else {
					say("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
					u, _ := r.ReadString('\n')
					say("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
					p, _ := r.ReadString('\n')
					log += "login " + plain(strings.TrimSpace(u)) + "|" + plain(strings.TrimSpace(p)) + "\n"
				}
				if strings.Contains(log, "wrong") {
					say("535 no")
				} else {
					say("235 yes")
				}
			case "DATA":
				say("354 go")
				for {
					x, err := r.ReadString('\n')
					if err != nil || x == ".\r\n" {
						break
					}
					log += x
				}
				say("250 ok")
				got <- log
			case "QUIT":
				say("221 bye")
				return
			default:
				log += line + "\n"
				say("250 ok")
			}
		}
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go serve(c)
		}
	}()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	return port, got
}

func TestEmail(t *testing.T) {
	web := httptest.NewUnstartedServer(nil) // only for its certificate
	web.StartTLS()
	defer web.Close()
	conf := &tls.Config{Certificates: web.TLS.Certificates}
	roots := x509.NewCertPool()
	roots.AddCert(web.Certificate())
	for _, c := range []struct{ security, ways, want string }{{"starttls", "PLAIN LOGIN", "auth |sam|pw"}, {"tls", "LOGIN", "login sam|pw"}} {
		port, got := post(t, conf, c.security == "tls", c.ways)
		s := mailbox(t, adapter.Values{"host": "127.0.0.1", "port": port, "security": c.security, "username": "sam", "password": "pw", "from": "Cachearr <c@example.com>"})
		if h := s.Check(t.Context()); h.State != adapter.Failed {
			t.Error("trusted an unknown certificate")
		}
		s.roots = &tls.Config{RootCAs: roots}
		if h := s.Check(t.Context()); h.State != adapter.OK {
			t.Fatalf("%+v", h)
		}
		m := message
		m.Title = "Amélie\r\nBcc: x@example.com"
		if err := s.SendTo(t.Context(), "a@example.com, b@example.com", m); err != nil {
			t.Fatal(err)
		}
		letter := <-got
		if !strings.Contains(letter, c.want) || !strings.Contains(letter, "RCPT TO:<b@example.com>") || strings.Contains(letter, "\nBcc:") || !strings.Contains(letter, "=?utf-8?q?Am=C3=A9lie") {
			t.Error(letter)
		}
		_, body, _ := strings.Cut(letter, "\r\n\r\n")
		if b, _ := io.ReadAll(quotedprintable.NewReader(strings.NewReader(body))); !strings.Contains(string(b), message.Text) || !strings.Contains(string(b), message.Link) {
			t.Error(string(b))
		}
		if err := s.SendTo(t.Context(), "me@example.com", m); err != nil {
			t.Fatal(err)
		}
		if letter := <-got; strings.Contains(letter, "a@example.com") || !strings.Contains(letter, "RCPT TO:<me@example.com>") {
			t.Error(letter)
		}
		s.v["password"] = "wrong"
		if h := s.Check(t.Context()); h.State != adapter.Failed || !strings.Contains(h.Message, "password") {
			t.Error(h)
		}
	}
	port, _ := post(t, nil, false, "PLAIN")
	s := mailbox(t, adapter.Values{"host": "127.0.0.1", "port": port, "from": "c@example.com"})
	if h := s.Check(t.Context()); h.State != adapter.Failed { // never falls back to no encryption
		t.Error(h)
	}
	if b, _ := json.Marshal(h(s, t)); strings.Contains(string(b), port) {
		t.Error("the address is in the message")
	}
}

func h(s *email, t *testing.T) adapter.Health { return s.Check(t.Context()) }

// Apprise's own answers, as its server gives them.
func TestApprise(t *testing.T) {
	status, reply, page, tag := 200, `{"error":null,"details":[]}`, "OK", ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			io.WriteString(w, page)
			return
		}
		var b struct{ Tag string }
		json.NewDecoder(r.Body).Decode(&b)
		tag = b.Tag
		w.WriteHeader(status)
		io.WriteString(w, reply)
	}))
	defer srv.Close()
	s := open(t, "apprise", adapter.Values{"url": srv.URL, "key": "home"})
	if err := s.Send(t.Context(), message); err != nil || tag != "all" {
		t.Error(err, tag)
	}
	for _, c := range []struct {
		status      int
		reply, want string
	}{
		{404, `{"error":"There was no configuration found"}`, "no services saved"},
		{424, `{"error":"One or more notification could not be sent","details":[]}`, "no services saved"},
		{424, `{"error":"One or more notification could not be sent","details":[["WARNING","now","Failed"]]}`, "couldn't deliver"},
		{424, "", "couldn't deliver"},
	} {
		status, reply = c.status, c.reply
		if err := s.Send(t.Context(), message); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Error(c.status, c.reply, err)
		}
	}
	for answer, want := range map[string]adapter.State{"OK": adapter.OK, `{"config_lock": false, "attach_lock": false}`: adapter.OK, "<html>Hello</html>": adapter.Failed} {
		page = answer
		if h := s.Check(t.Context()); h.State != want {
			t.Error(answer, h)
		}
	}
}

func TestWebhookTrouble(t *testing.T) {
	status := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status); io.WriteString(w, "thanks") }))
	s := open(t, "webhook", adapter.Values{"webhook": srv.URL})
	if err := s.Send(t.Context(), message); err != nil { // the answer can be anything
		t.Error(err)
	}
	status = 401
	if err := s.Send(t.Context(), message); err == nil || !strings.Contains(err.Error(), "authorization header") {
		t.Error(err)
	}
	srv.Close()
	if err := s.Send(t.Context(), message); err == nil || err.Error() != "Couldn't reach the webhook." {
		t.Error(err)
	}
}

func TestServerAndAddresses(t *testing.T) {
	page := `{"healthy":true}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/health" {
			t.Error(r.URL.Path)
		}
		io.WriteString(w, page)
	}))
	defer srv.Close()
	reg := adapter.NewRegistry()
	Register(reg)
	s := with(t, reg, "ntfy", adapter.Values{"url": srv.URL})
	if h := s.Check(t.Context()); h.State != adapter.OK {
		t.Error(h)
	}
	page = "<html>"
	if h := s.Check(t.Context()); h.State != adapter.Failed {
		t.Error(h)
	}
	own := adapter.NewRegistry()
	Own(own)
	for to, want := range map[string]adapter.State{"a@example.com, Bo <b@example.com>": adapter.OK, "a@example.com, bo": adapter.Failed} {
		if h := with(t, own, "addresses", adapter.Values{"to": to}).Check(t.Context()); h.State != want {
			t.Error(to, h)
		}
	}
}
