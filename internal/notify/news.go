package notify

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"cachearr/internal/auth"
	"cachearr/internal/events"
)

// Kind is something people can be told about.
type Kind struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Group string `json:"group"`
	Usual bool   `json:"usual"` // on until someone chooses

	need auth.Permission // for a person to get it by email
}

const mine = "mine_"

// People can also get news about their own requests. Channels can't: nobody's in particular.
var personal = []Kind{
	{mine + "approved", "My request is approved", "My requests", true, auth.CreateRequests},
	{mine + "declined", "My request is declined", "My requests", true, auth.CreateRequests},
	{mine + "ready", "My request is ready to watch", "My requests", true, auth.CreateRequests},
}

var shared = []Kind{
	{"requested", "Someone requests a title", "Requests", true, auth.ApproveRequests},
	{"approved", "A request is approved", "Requests", false, auth.ApproveRequests},
	{"declined", "A request is declined", "Requests", false, auth.ApproveRequests},
	{"withdrawn", "Someone takes back a request", "Requests", false, auth.ApproveRequests},
	{"ready", "Something is ready to watch", "Library", true, auth.ViewLibrary},
	{"added", "Someone adds a title", "Library", false, auth.ManageLibrary},
	{"imported", "An import from Sonarr or Radarr finishes", "Library", true, auth.ManageIntegrations},
	{"removed", "Someone removes a title", "Library", true, auth.ManageLibrary},
	{"changed", "Someone changes a title", "Library", false, auth.ManageLibrary},
	{"upgraded", "A file is replaced with a better one", "Library", false, auth.ManageLibrary},
	{"switched", "A backup copy takes over", "Library", false, auth.ManageLibrary},
	{"broken", "A file breaks", "Library", false, auth.ManageLibrary},
	{"unrepaired", "No replacement is found for a broken file", "Library", true, auth.ManageLibrary},
	{"missing", "Nothing is found after several searches", "Library", false, auth.ManageLibrary},
	{"blocked", "A release is blocked for good", "Library", false, auth.ManageLibrary},
	{"signed_in", "Someone signs in or out", "People", false, auth.ManageUsers},
	{"account", "Someone's account changes", "People", false, auth.ManageUsers},
	{"paused", "Repairs pause because too much failed at once", "System", true, auth.ManageLibrary},
	{"service_down", "A service stops working", "System", true, auth.ManageIntegrations},
	{"service_up", "A service works again", "System", true, auth.ManageIntegrations},
	{"expiring", "A debrid plan is about to end", "System", true, auth.ManageIntegrations},
	{"backup_failed", "A backup of Cachearr fails", "System", true, auth.ManageIntegrations},
	{"backup_made", "A backup of Cachearr is made", "System", false, auth.ManageIntegrations},
	{"settings", "Someone changes settings or services", "System", false, auth.ManageSystem},
}

// item is one piece of news.
type item struct {
	kind, title, text, path string
	user                    string // the one person it's for, or empty
	by                      string // who's behind it, as in "Added by Sam", unless the title says so
	doer                    string // the username of the person whose own act it is
}

type event struct {
	id, at                              int64
	actor, action, subject, detail, ref string
	part                                string // the episodes it's about
	actorName, subjectName              string
}

// place is what an address needs to open the episode, if it's about one.
func (e event) place() string {
	if at := events.Place(e.part); at != "" {
		return "?episode=" + at
	}
	return ""
}

var whichFirst = regexp.MustCompile(`^(?:Season \d+|Specials),[^:]*`)

// whichOnes keeps only the episodes from the text of what's ready. The release and its service are for
// those who manage the library.
func whichOnes(text string) string { return whichFirst.FindString(text) }

// News from the library reads the same for movies and shows.
var library = map[string]struct{ kind, title, by string }{
	"linked":        {"ready", "%s is ready to watch", "Chosen"},
	"upgraded":      {"upgraded", "%s has a better file", "Replaced"},
	"switched":      {"switched", "%s switched to its backup copy", "Switched"},
	"broken":        {"broken", "The file of %s is broken", "Found"},
	"repair_failed": {"unrepaired", "No replacement found yet for %s", ""},
	"not_found":     {"missing", "Nothing found yet for %s", ""},
}

// read turns an event into news, often none.
func (s *Service) read(ctx context.Context, tx *sql.Tx, e event) ([]item, error) {
	if out := did(e); out != nil {
		return out, nil
	}
	area, what, _ := strings.Cut(e.action, ".")
	switch area {
	case "movie", "show":
		x, ok := library[what]
		if !ok {
			return nil, nil
		}
		by := x.by + " by " + e.who()
		if x.by == "" || x.kind == "ready" && e.actor == events.System {
			var err error
			if by, err = origin(ctx, tx, e.ref); err != nil {
				return nil, err
			}
		}
		out := []item{{kind: x.kind, title: fmt.Sprintf(x.title, e.subject), text: e.detail, path: "/" + area + "s/" + e.ref + e.place(), by: by}}
		if x.kind != "ready" {
			return out, nil
		}
		// An import tells of its titles all at once, when it's done.
		var imported bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM imports WHERE title_id=? AND started_at<=? AND (ended_at=0 OR ended_at>=?))", e.ref, e.at, e.at).Scan(&imported); err != nil {
			return nil, err
		}
		if imported {
			out = nil
		}
		people, err := s.arrived(ctx, tx, e.ref)
		for _, p := range people {
			out = append(out, item{kind: mine + "ready", title: e.subject + " is ready to watch", text: arrival(area), path: "/" + area + "s/" + e.ref + e.place(), user: p})
		}
		return out, err
	case "request":
		return s.readRequest(ctx, tx, what, e)
	case "integration":
		page, err := events.ServicePage(ctx, tx, e.subject)
		if err != nil {
			return nil, err
		}
		at := item{path: page, text: e.detail, by: "Noticed by " + e.who()}
		switch what {
		case "health_error":
			at.kind, at.title = "service_down", e.subject+" has a problem"
		case "health_ok":
			var before string
			err := tx.QueryRowContext(ctx, "SELECT action FROM events WHERE id<? AND subject=? AND action LIKE 'integration.%' AND action<>'integration.changed' ORDER BY id DESC LIMIT 1", e.id, e.subject).Scan(&before)
			if errors.Is(err, sql.ErrNoRows) || err == nil && before != "integration.health_error" {
				return nil, nil
			} else if err != nil {
				return nil, err
			}
			at.kind, at.title, at.text = "service_up", e.subject+" works again", ""
		case "expiring":
			at.kind, at.title = "expiring", "Your "+e.subject+" plan ends soon"
		default:
			return nil, nil
		}
		return []item{at}, nil
	case "health":
		switch what {
		case "paused":
			return []item{{kind: "paused", title: "Repairs are paused", text: e.detail + " Something bigger is probably wrong, such as a mount that's down, so Cachearr is leaving your files alone. It soon reads them again, and goes on by itself if most of them are fine.", path: "/files", by: "Paused by " + e.who()}}, nil
		case "help":
			return []item{{kind: "paused", title: "Repairs need your help", text: e.detail + " Cachearr read them again after the pause. Check your debrid service and the mount, then choose what to do on the File Health page.", path: "/files", by: "Paused by " + e.who()}}, nil
		case "stood_in":
			return []item{{kind: "paused", title: "Backups took over", text: "While repairs are paused, " + e.detail, path: "/files", by: "Switched by " + e.who()}}, nil
		case "continued":
			return []item{{kind: "paused", title: "Repairs started again", text: "Most files can be read again. " + e.detail, path: "/files", by: "Started again by " + e.who()}}, nil
		case "recovered", "resumed":
			text := "The files can be read again."
			if what == "resumed" {
				text = ""
			}
			return []item{{kind: "paused", title: "Repairs started again", text: text, path: "/files", by: "Started again by " + e.who()}}, nil
		}
	case "import":
		if what == "finished" {
			return []item{{kind: "imported", title: "The import is finished", text: e.detail, path: "/settings/import"}}, nil
		}
	case "app_backup":
		switch what {
		case "failed":
			return []item{{kind: "backup_failed", title: "Cachearr couldn't be backed up", text: e.subject + ": " + e.detail, path: "/settings/backups"}}, nil
		case "made":
			return []item{{kind: "backup_made", title: "Cachearr is backed up", text: "Kept in " + e.subject + ".", path: "/settings/backups"}}, nil
		}
	case "release":
		if what == "blocked" {
			return []item{{kind: "blocked", title: "A release is blocked", text: e.subject + ": " + e.detail, path: "/files", by: "Blocked by " + e.who()}}, nil
		}
	}
	return nil, nil
}

func arrival(area string) string {
	if area == "show" {
		return "You asked for it, and the first episodes are here."
	}
	return "You asked for it, and it's here."
}

// arrived lists who asked for a title and hasn't been told that it's there.
func (s *Service) arrived(ctx context.Context, tx *sql.Tx, title string) (out []string, err error) {
	rows, err := tx.QueryContext(ctx, "UPDATE requests SET ready_at=? WHERE status='approved' AND ready_at=0 AND title_id=? AND user_id IN (SELECT id FROM users) RETURNING user_id", s.Now().Unix(), title)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *Service) readRequest(ctx context.Context, tx *sql.Tx, what string, e event) ([]item, error) {
	var user, username, name, kind, titleID string
	var year int
	var there bool
	err := tx.QueryRowContext(ctx, `SELECT u.id,u.username,u.name,r.kind,r.year,r.title_id,
		EXISTS(SELECT 1 FROM movies m WHERE m.id=r.title_id AND m.link<>'') OR EXISTS(SELECT 1 FROM episodes x WHERE x.show_id=r.title_id AND x.link<>'')
		FROM requests r JOIN users u ON u.id=r.user_id WHERE r.id=?`, e.ref).Scan(&user, &username, &name, &kind, &year, &titleID, &there)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil // taken back, or the person is gone
	}
	if err != nil {
		return nil, err
	}
	if name == "" {
		name = username
	}
	full := e.subject
	if year > 0 {
		full = fmt.Sprintf("%s (%d)", e.subject, year)
	}
	switch what {
	case "created":
		text := "It's waiting for approval."
		if e.detail == "auto" {
			text = "It needs no approval."
		}
		return []item{{kind: "requested", title: name + " requested " + full, text: text, path: "/requests"}}, nil
	case "approved":
		var out []item
		if e.actor != events.System {
			out = append(out, item{kind: "approved", title: full + " is approved", text: "Requested by " + name + ", approved by " + e.who() + ".", path: "/requests"})
		}
		if there { // it was already watchable, so there's no more news to wait for
			if _, err := s.arrived(ctx, tx, titleID); err != nil {
				return nil, err
			}
			return append(out, item{kind: mine + "ready", title: e.subject + " is ready to watch", text: arrival(kind), path: "/" + kind + "s/" + titleID, user: user}), nil
		}
		if e.actor != events.System && e.actor != username {
			out = append(out, item{kind: mine + "approved", title: "Your request for " + full + " is approved", text: "Cachearr is looking for it now.", path: "/requests", user: user, by: "Approved by " + e.who()})
		}
		return out, nil
	case "declined":
		text := ""
		if e.detail != "" {
			text = "Reason: " + e.detail
		}
		out := []item{{kind: "declined", title: full + " is declined", text: strings.TrimSpace("Requested by " + name + ", declined by " + e.who() + ". " + text), path: "/requests"}}
		if e.actor != username {
			out = append(out, item{kind: mine + "declined", title: "Your request for " + full + " is declined", text: text, path: "/requests", user: user, by: "Declined by " + e.who()})
		}
		return out, nil
	}
	return nil, nil
}
