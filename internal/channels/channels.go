// Package channels sends notifications by email and push, and to other services through webhooks and Apprise.
package channels

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"time"
	"unicode/utf8"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

// Register adds every channel.
func Register(r *adapter.Registry) {
	add := func(typ, name, about string, fields []adapter.Field, open func(adapter.Values) adapter.Service) {
		r.Register(adapter.Definition{Kind: adapter.Notifier, Type: typ, Name: name, Description: about, Fields: fields,
			New: func(v adapter.Values) (adapter.Service, error) { return open(v), nil }})
	}
	add("webhook", "Webhook", "Sends JSON to any address, such as Home Assistant or n8n.", []adapter.Field{
		{Key: "webhook", Label: "Address", Type: adapter.Secret, Required: true, Help: "A full address, starting with http:// or https://."},
		{Key: "authorization", Label: "Authorization header", Type: adapter.Secret, Help: "Optional. Sent as it is, for example Bearer and a token."},
	}, func(v adapter.Values) adapter.Service {
		return newWebhook(v["webhook"], v["authorization"])
	})
	add("ntfy", "ntfy", "Sends push messages through ntfy.sh or your own ntfy server.", []adapter.Field{
		{Key: "url", Label: "Address", Type: adapter.URL, Required: true, Default: "https://ntfy.sh"},
		{Key: "topic", Label: "Topic", Type: adapter.Secret, Required: true, Help: "On ntfy.sh, anyone who knows the topic can read it, so make it hard to guess."},
		{Key: "token", Label: "Access token", Type: adapter.Secret, Help: "Only for topics that need one."},
	}, func(v adapter.Values) adapter.Service {
		return &ntfy{remote.New("ntfy", v["url"], v["url"] != "https://ntfy.sh", remote.Bearer(v["token"])), v["topic"]}
	})
	add("apprise", "Apprise", "Passes messages to an Apprise API server, which reaches over a hundred other services.", []adapter.Field{
		{Key: "url", Label: "Address", Type: adapter.URL, Required: true, Default: "http://apprise:8000"},
		{Key: "key", Label: "Configuration key", Type: adapter.Secret, Required: true, Help: "The name of the configuration saved on your Apprise server."},
		{Key: "tag", Label: "Tag", Type: adapter.Text, Help: "Optional. Only services with this tag get the message."},
	}, func(v adapter.Values) adapter.Service {
		return &apprise{remote.New("Apprise", v["url"], true, nil), v["key"], v["tag"]}
	})
	registerEmail(r)
}

func connected(details ...adapter.Detail) adapter.Health {
	return adapter.Health{State: adapter.OK, Message: "Connected", Details: details}
}

// cut shortens text to a service's limit, counted in bytes so it holds however they count.
func cut(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	s = s[:limit-len("…")]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + "…"
}

type webhook struct {
	c   *remote.Client
	bad bool // whether the address can't be one
}

const badHook = "That isn't a full address, starting with http:// or https://."

func newWebhook(address, authorization string) *webhook {
	u, err := url.Parse(address)
	return &webhook{remote.New("The webhook", address, false, func(r *http.Request) {
		if authorization != "" {
			r.Header.Set("Authorization", authorization)
		}
	}), err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http"}
}

func (w *webhook) Check(context.Context) adapter.Health {
	if w.bad {
		return remote.Failed(badHook, "Copy the whole address again.")
	}
	return adapter.Health{State: adapter.OK, Message: "Saved. Use Send a test to try it."}
}

func (w *webhook) Send(ctx context.Context, m adapter.Message) error {
	if w.bad {
		return &remote.Outage{Message: badHook}
	}
	status, err := w.c.JSON(ctx, "POST", "", map[string]any{"title": m.Title, "message": m.Text, "link": m.Link, "events": m.Events, "at": m.At.UTC().Format(time.RFC3339)}, nil)
	if status == 404 || status == 410 {
		return &remote.Outage{Message: "That webhook no longer exists. Create another one and save its address here."}
	}
	return w.c.Need(status, err)
}

type ntfy struct {
	c     *remote.Client
	topic string
}

var topicRE = regexp.MustCompile(`^[-_A-Za-z0-9]{1,64}$`)

func (n *ntfy) Check(ctx context.Context) adapter.Health {
	if !topicRE.MatchString(n.topic) {
		return remote.Failed("That isn't a topic ntfy accepts.", "Use up to 64 letters, digits, dashes and underscores.")
	}
	var r struct {
		OK bool `json:"success"`
	}
	status, err := n.c.JSON(ctx, "GET", "/"+n.topic+"/auth", nil, &r)
	if status == 401 || status == 403 {
		return remote.Failed("ntfy doesn't allow this topic to be used.", "Check the topic and the access token.")
	}
	if h, bad := n.c.Problem(status, err); bad {
		return h
	}
	if status != 200 || !r.OK {
		return remote.Failed("That address doesn't answer like ntfy.", "Check the address.")
	}
	return connected()
}

func (n *ntfy) Send(ctx context.Context, m adapter.Message) error {
	b := map[string]any{"topic": n.topic, "title": cut(m.Title, 250), "message": cut(m.Text, 3900)}
	if m.Text == "" {
		b["message"] = m.Title
	}
	if m.Link != "" {
		b["click"] = m.Link
	}
	return n.c.Need(n.c.JSON(ctx, "POST", "/", b, nil))
}

type apprise struct {
	c        *remote.Client
	key, tag string
}

func (a *apprise) Check(ctx context.Context) adapter.Health {
	res, _, err := a.c.Raw(ctx, "GET", "/status", nil, 1<<20)
	status := 0
	if res != nil {
		status = res.StatusCode
	}
	if h, bad := a.c.Problem(status, err); bad {
		return h
	}
	if status != 200 {
		return remote.Failed("That address doesn't answer like an Apprise API server.", "Check the address, and that the server is up to date.")
	}
	return adapter.Health{State: adapter.OK, Message: "Connected. Use Send a test to try the key."}
}

func (a *apprise) Send(ctx context.Context, m adapter.Message) error {
	b := map[string]any{"title": m.Title, "body": m.Text, "type": "info", "format": "text"}
	if m.Text == "" {
		b["body"] = m.Title
	}
	if m.Link != "" {
		b["body"] = fmt.Sprint(b["body"], "\n\n", m.Link)
	}
	if a.tag != "" {
		b["tag"] = a.tag
	}
	status, err := a.c.JSON(ctx, "POST", "/notify/"+url.PathEscape(a.key), b, nil)
	if status == 204 || status == 404 {
		return &remote.Outage{Message: "Apprise has no services saved under that key and tag."}
	}
	if status == 424 {
		return &remote.Outage{Message: "Apprise couldn't deliver to at least one of its services. Its log has the details."}
	}
	return a.c.Need(status, err)
}
