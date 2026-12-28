// Package channels sends notifications through chat, push and email services.
package channels

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

// Register adds every channel. fakes points some at a development server.
func Register(r *adapter.Registry, fakes map[string]string) {
	base := func(typ, real string) string {
		if f := fakes[typ]; f != "" {
			return f
		}
		return real
	}
	add := func(typ, name, about string, fields []adapter.Field, open func(adapter.Values) adapter.Service) {
		r.Register(adapter.Definition{Kind: adapter.Notifier, Type: typ, Name: name, Description: about, Fields: fields,
			New: func(v adapter.Values) (adapter.Service, error) { return open(v), nil }})
	}
	hook := func(help string) []adapter.Field {
		return []adapter.Field{{Key: "webhook", Label: "Webhook address", Type: adapter.Secret, Required: true, Help: help}}
	}
	add("discord", "Discord", "Posts in a Discord channel.", hook("In Discord, open the channel's settings, then Integrations, Webhooks, New Webhook, Copy Webhook URL."), func(v adapter.Values) adapter.Service {
		return &discord{hooked(v["webhook"], "Discord", fakes["discord"], "discord.com", "discordapp.com", "canary.discord.com", "ptb.discord.com")}
	})
	add("slack", "Slack", "Posts in a Slack channel.", hook("In Slack's app settings, turn on Incoming Webhooks and add one for the channel."), func(v adapter.Values) adapter.Service {
		return &slack{hooked(v["webhook"], "Slack", fakes["slack"], "hooks.slack.com", "hooks.slack-gov.com")}
	})
	add("webhook", "Webhook", "Sends JSON to any address, such as Home Assistant or n8n.", []adapter.Field{
		{Key: "webhook", Label: "Address", Type: adapter.Secret, Required: true, Help: "A full address, starting with http:// or https://."},
		{Key: "authorization", Label: "Authorization header", Type: adapter.Secret, Help: "Optional. Sent as it is, for example Bearer and a token."},
	}, func(v adapter.Values) adapter.Service {
		h := hooked(v["webhook"], "The webhook", "")
		h.c.Auth = func(r *http.Request) {
			if a := v["authorization"]; a != "" {
				r.Header.Set("Authorization", a)
			}
		}
		return &webhook{h}
	})
	add("telegram", "Telegram", "Sends messages from your own Telegram bot.", []adapter.Field{
		{Key: "token", Label: "Bot token", Type: adapter.Secret, Required: true, Help: "Create a bot with @BotFather in Telegram and copy its token."},
		{Key: "chat", Label: "Chat ID", Type: adapter.Text, Required: true, Help: "The number of the chat, group or channel, or @channelname. Send your bot a message first, or add it to the group."},
	}, func(v adapter.Values) adapter.Service {
		return &telegram{remote.New("Telegram", base("telegram", "https://api.telegram.org")+"/bot"+url.PathEscape(v["token"]), false, nil), v["chat"]}
	})
	add("pushover", "Pushover", "Sends push messages to phones with Pushover.", []adapter.Field{
		{Key: "token", Label: "Application token", Type: adapter.Secret, Required: true, Help: "Create an application on Pushover's site and copy its token.", Link: "https://pushover.net/apps/build"},
		{Key: "user", Label: "User or group key", Type: adapter.Secret, Required: true, Help: "Shown on Pushover's front page once you're signed in."},
	}, func(v adapter.Values) adapter.Service {
		return &pushover{remote.New("Pushover", base("pushover", "https://api.pushover.net"), false, nil), v["token"], v["user"]}
	})
	add("ntfy", "ntfy", "Sends push messages through ntfy.sh or your own ntfy server.", []adapter.Field{
		{Key: "url", Label: "Address", Type: adapter.URL, Required: true, Default: "https://ntfy.sh"},
		{Key: "topic", Label: "Topic", Type: adapter.Secret, Required: true, Help: "On ntfy.sh, anyone who knows the topic can read it, so make it hard to guess."},
		{Key: "token", Label: "Access token", Type: adapter.Secret, Help: "Only for topics that need one."},
	}, func(v adapter.Values) adapter.Service {
		return &ntfy{remote.New("ntfy", v["url"], v["url"] != "https://ntfy.sh", remote.Bearer(v["token"])), v["topic"]}
	})
	add("gotify", "Gotify", "Sends push messages through your Gotify server.", []adapter.Field{
		{Key: "url", Label: "Address", Type: adapter.URL, Required: true, Default: "http://gotify"},
		{Key: "token", Label: "Application token", Type: adapter.Secret, Required: true, Help: "In Gotify, open Apps, create one and copy its token."},
	}, func(v adapter.Values) adapter.Service {
		return &gotify{remote.New("Gotify", v["url"], true, func(r *http.Request) { r.Header.Set("X-Gotify-Key", v["token"]) })}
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

// untested is for services that can only be tried by sending something.
var untested = adapter.Health{State: adapter.OK, Message: "Saved. Use Send a test to try it."}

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

// hooked is a service reached through a secret address.
type hook struct {
	c   *remote.Client
	bad string // what's wrong with the address
}

func hooked(address, name, fake string, hosts ...string) hook {
	u, err := url.Parse(address)
	ok := err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http" && len(hosts) == 0)
	if ok && len(hosts) > 0 {
		ok = false
		for _, h := range hosts {
			ok = ok || strings.EqualFold(u.Host, h)
		}
	}
	ok = ok || fake != "" && strings.HasPrefix(address, fake)
	h := hook{c: remote.New(name, address, false, nil)}
	if !ok {
		h.bad = "That isn't a webhook address from " + name + "."
		if len(hosts) == 0 {
			h.bad = "That isn't a full address, starting with http:// or https://."
		}
	}
	return h
}

func (h hook) check() (adapter.Health, bool) {
	if h.bad != "" {
		return remote.Failed(h.bad, "Copy the whole address again."), true
	}
	return adapter.Health{}, false
}

func (h hook) post(ctx context.Context, body any) error {
	if h.bad != "" {
		return &remote.Outage{Message: h.bad}
	}
	status, err := h.c.JSON(ctx, "POST", "", body, nil)
	if status == 404 || status == 410 {
		return &remote.Outage{Message: "That webhook no longer exists. Create another one and save its address here."}
	}
	return h.c.Need(status, err)
}

type discord struct{ hook }

func (d *discord) Check(ctx context.Context) adapter.Health {
	if h, bad := d.check(); bad {
		return h
	}
	var r struct {
		Name string `json:"name"`
	}
	status, err := d.c.JSON(ctx, "GET", "", nil, &r)
	if status == 401 || status == 404 {
		return remote.Failed("Discord doesn't know that webhook.", "It may have been deleted. Create another one and save its address here.")
	}
	if h, bad := d.c.Problem(status, err); bad {
		return h
	}
	if status != 200 {
		return remote.Failed(fmt.Sprintf("Discord refused the request (error %d).", status), "Copy the whole address again.")
	}
	return connected(adapter.Detail{Label: "Webhook", Value: r.Name})
}

func (d *discord) Send(ctx context.Context, m adapter.Message) error {
	embed := map[string]any{"title": cut(m.Title, 256), "description": cut(m.Text, 4000)}
	if m.Link != "" {
		embed["url"] = m.Link
	}
	// No one is mentioned, whatever a title contains.
	return d.post(ctx, map[string]any{"embeds": []any{embed}, "allowed_mentions": map[string]any{"parse": []string{}}})
}

type slack struct{ hook }

func (s *slack) Check(context.Context) adapter.Health {
	if h, bad := s.check(); bad {
		return h
	}
	return untested
}

var slackSafe = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func (s *slack) Send(ctx context.Context, m adapter.Message) error {
	text := "*" + slackSafe.Replace(strings.ReplaceAll(m.Title, "*", "")) + "*"
	if m.Text != "" {
		text += "\n" + slackSafe.Replace(cut(m.Text, 3000))
	}
	if m.Link != "" {
		text += "\n<" + m.Link + "|Open Cachearr>"
	}
	return s.post(ctx, map[string]any{"text": text})
}

type webhook struct{ hook }

func (w *webhook) Check(context.Context) adapter.Health {
	if h, bad := w.check(); bad {
		return h
	}
	return untested
}

func (w *webhook) Send(ctx context.Context, m adapter.Message) error {
	return w.post(ctx, map[string]any{"title": m.Title, "message": m.Text, "link": m.Link, "events": m.Events, "at": m.At.UTC().Format(time.RFC3339)})
}

type telegram struct {
	c    *remote.Client
	chat string
}

type telegramReply struct {
	OK     bool   `json:"ok"`
	Why    string `json:"description"`
	Result struct {
		Title     string `json:"title"`
		FirstName string `json:"first_name"`
	} `json:"result"`
}

func (t *telegram) call(ctx context.Context, method string, body any) (telegramReply, adapter.Health, bool) {
	var r telegramReply
	status, err := t.c.JSON(ctx, "POST", "/"+method, body, &r)
	if status == 401 || status == 404 {
		return r, remote.Failed("Telegram didn't accept the bot token.", "Copy the token again from @BotFather."), true
	}
	if h, bad := t.c.Problem(status, err); bad {
		return r, h, true
	}
	if !r.OK {
		return r, remote.Failed("Telegram can't write to that chat.", "Check the chat ID, and that your bot is in the chat. For a private chat, send the bot a message first."), true
	}
	return r, adapter.Health{}, false
}

func (t *telegram) Check(ctx context.Context) adapter.Health {
	r, h, bad := t.call(ctx, "getChat", map[string]any{"chat_id": t.chat})
	if bad {
		return h
	}
	return connected(adapter.Detail{Label: "Chat", Value: r.Result.Title + r.Result.FirstName})
}

func (t *telegram) Send(ctx context.Context, m adapter.Message) error {
	if _, h, bad := t.call(ctx, "sendMessage", map[string]any{"chat_id": t.chat, "text": cut(plain(m), 4000), "link_preview_options": map[string]bool{"is_disabled": true}}); bad {
		return &remote.Outage{Message: h.Message}
	}
	return nil
}

// plain is a message as one piece of text, for services without separate titles.
func plain(m adapter.Message) string {
	out := m.Title
	if m.Text != "" {
		out += "\n\n" + m.Text
	}
	if m.Link != "" {
		out = cut(out, 3500) + "\n\n" + m.Link
	}
	return out
}

type pushover struct {
	c           *remote.Client
	token, user string
}

func (p *pushover) call(ctx context.Context, path string, f remote.Form) (adapter.Health, bool) {
	f["token"], f["user"] = p.token, p.user
	var r struct {
		Status int `json:"status"`
	}
	status, err := p.c.JSON(ctx, "POST", path, f, &r)
	if status == 400 {
		return remote.Failed("Pushover didn't accept the token or the key.", "Copy both again from Pushover's site."), true
	}
	if h, bad := p.c.Problem(status, err); bad {
		return h, true
	}
	if status != 200 || r.Status != 1 {
		return remote.Failed(fmt.Sprintf("Pushover refused the request (error %d).", status), "Check the token and the key."), true
	}
	return adapter.Health{}, false
}

func (p *pushover) Check(ctx context.Context) adapter.Health {
	if h, bad := p.call(ctx, "/1/users/validate.json", remote.Form{}); bad {
		return h
	}
	return connected()
}

func (p *pushover) Send(ctx context.Context, m adapter.Message) error {
	f := remote.Form{"title": cut(m.Title, 250), "message": cut(m.Text, 1000)}
	if m.Text == "" {
		f["message"] = cut(m.Title, 1000)
	}
	if m.Link != "" && len(m.Link) <= 512 {
		f["url"], f["url_title"] = m.Link, "Open Cachearr"
	}
	if h, bad := p.call(ctx, "/1/messages.json", f); bad {
		return &remote.Outage{Message: h.Message}
	}
	return nil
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

type gotify struct{ c *remote.Client }

func (g *gotify) Check(ctx context.Context) adapter.Health {
	var r struct {
		Health string `json:"health"`
	}
	status, err := g.c.JSON(ctx, "GET", "/health", nil, &r)
	if h, bad := g.c.Problem(status, err); bad {
		return h
	}
	if status != 200 || r.Health == "" {
		return remote.Failed("That address doesn't answer like Gotify.", "Check the address.")
	}
	return adapter.Health{State: adapter.OK, Message: "Connected. Use Send a test to try the token."}
}

func (g *gotify) Send(ctx context.Context, m adapter.Message) error {
	b := map[string]any{"title": m.Title, "message": m.Text, "priority": 5}
	if m.Text == "" {
		b["message"] = m.Title
	}
	if m.Link != "" {
		b["extras"] = map[string]any{"client::notification": map[string]any{"click": map[string]string{"url": m.Link}}}
	}
	return g.c.Need(g.c.JSON(ctx, "POST", "/message", b, nil))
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
