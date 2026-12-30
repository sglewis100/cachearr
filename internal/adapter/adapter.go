// Package adapter defines how outside services plug in. An adapter describes its own settings
// and capabilities; the interface builds its forms from that, and core code asks about
// capabilities, never about a service by name.
package adapter

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

type Kind string

const (
	Debrid      Kind = "debrid"
	Mount       Kind = "mount"
	Acquirer    Kind = "acquirer"
	Indexer     Kind = "indexer"
	Subtitles   Kind = "subtitles"
	MediaServer Kind = "media_server"
	Metadata    Kind = "metadata"
	Ratings     Kind = "ratings"   // what other sites think of a title
	Numbering   Kind = "numbering" // how another site numbers episodes
	Notifier    Kind = "notifier"
	Manager     Kind = "manager" // another app whose library can be imported
	Storage     Kind = "storage" // where copies of Cachearr's own data are kept
)

type Capability string

const (
	CacheCheck Capability = "cache_check" // can check the cache without adding anything
	Usenet     Capability = "usenet"
)

type FieldType string

const (
	Text   FieldType = "text"
	Secret FieldType = "secret" // encrypted, and never sent back to the browser
	URL    FieldType = "url"
	Folder FieldType = "folder" // as the container sees it
	Number FieldType = "number"
	Bool   FieldType = "bool"
	Select FieldType = "select"
)

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type Field struct {
	Key      string    `json:"key"`
	Label    string    `json:"label"`
	Type     FieldType `json:"type"`
	Required bool      `json:"required"`
	Help     string    `json:"help,omitempty"`
	Link     string    `json:"link,omitempty"`
	Default  string    `json:"default,omitempty"`
	Options  []Option  `json:"options,omitempty"`
	// Address marks a setting that decides where secrets are sent. URLs always do.
	Address bool `json:"address,omitempty"`
}

// Values holds one integration's settings, all as text.
type Values map[string]string

type State string

const (
	Unknown State = "unknown"
	OK      State = "ok"
	Warning State = "warning"
	Failed  State = "error"
)

type Detail struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Health is what a check found, worded for the person who has to act on it.
type Health struct {
	State     State    `json:"state"`
	Message   string   `json:"message,omitempty"`
	Fix       string   `json:"fix,omitempty"`
	Details   []Detail `json:"details,omitempty"`
	ExpiresAt int64    `json:"expiresAt,omitempty"`
	Told      State    `json:"told,omitempty"` // what people were last told, which a single failed check doesn't change
}

// Service is a configured, usable adapter. Each kind adds its own methods on top.
type Service interface {
	Check(context.Context) Health
}

type Definition struct {
	Kind         Kind                          `json:"kind"`
	Type         string                        `json:"type"`
	Name         string                        `json:"name"`
	Description  string                        `json:"description"`
	Capabilities []Capability                  `json:"capabilities"`
	Fields       []Field                       `json:"fields"`
	New          func(Values) (Service, error) `json:"-"`
}

type Registry struct{ defs map[string]Definition }

func NewRegistry() *Registry { return &Registry{defs: map[string]Definition{}} }

// Register adds an adapter. A bad definition is a programming mistake, so it stops the app at start.
func (r *Registry) Register(d Definition) {
	if _, dup := r.defs[d.Type]; dup || d.Type == "" || d.Kind == "" || d.New == nil {
		panic(fmt.Sprintf("adapter %q is incomplete or registered twice", d.Type))
	}
	if d.Capabilities == nil {
		d.Capabilities = []Capability{}
	}
	r.defs[d.Type] = d
}

func (r *Registry) Get(typ string) (Definition, bool) { d, ok := r.defs[typ]; return d, ok }

func (r *Registry) List() []Definition {
	out := make([]Definition, 0, len(r.defs))
	for _, d := range r.defs {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Validate cleans the values and returns a message for each field that needs attention.
func (d Definition) Validate(in Values) (Values, map[string]string) {
	out, bad := Values{}, map[string]string{}
	known := map[string]bool{}
	for _, f := range d.Fields {
		known[f.Key] = true
		v, given := in[f.Key]
		v = strings.TrimSpace(v)
		if !given && f.Default != "" {
			v = f.Default
		}
		if v == "" {
			if f.Required {
				bad[f.Key] = f.Label + " is required."
			} else if given && f.Default != "" { // emptied on purpose, so the default must not come back
				out[f.Key] = ""
			}
			continue
		}
		if msg := f.check(v); msg != "" {
			bad[f.Key] = msg
			continue
		}
		out[f.Key] = v
	}
	for k := range in {
		if !known[k] {
			bad[k] = "This setting isn't used by " + d.Name + "."
		}
	}
	return out, bad
}

func (f Field) check(v string) string {
	if utf8.RuneCountInString(v) > 2000 {
		return f.Label + " is too long."
	}
	if strings.ContainsFunc(v, func(r rune) bool { return r < 32 || r == 127 }) {
		return f.Label + " contains characters that aren't allowed."
	}
	switch f.Type {
	case Bool:
		if v != "true" && v != "false" {
			return "Choose on or off."
		}
	case Number:
		if strings.Trim(v, "0123456789") != "" || len(v) > 12 {
			return "Enter a whole number."
		}
	case URL:
		if !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") {
			return "Start the address with http:// or https://."
		}
	case Select:
		for _, o := range f.Options {
			if o.Value == v {
				return ""
			}
		}
		return "Choose one of the options."
	}
	return ""
}
