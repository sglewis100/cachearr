package notify

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"cachearr/internal/events"
)

// deed is something a person did, told as "Sam " and then what.
type deed struct{ kind, say, path string }

// In what's said, {s} is what it's about and {d} the detail. {of} is " for Sam", or nothing when
// people did it to their own account.
var deeds = map[string]deed{
	"movie.added":           {"added", "added {s}", "/movies/"},
	"movie.removed":         {"removed", "removed {s}", "/movies"},
	"movie.retitled":        {"changed", "changed the title of {s} to {d}", "/movies/"},
	"movie.profile_changed": {"changed", "changed the quality of {s} to {d}", "/movies/"},
	"movie.reported":        {"changed", "reported the file of {s} as wrong", "/movies/"},
	"show.added":            {"added", "added {s}", "/shows/"},
	"show.removed":          {"removed", "removed {s}", "/shows"},
	"show.reported":         {"changed", "reported a file of {s} as wrong", "/shows/"},
	"show.kind_changed":     {"changed", "set {s} to be searched by {d}", "/shows/"},
	"show.keep_changed":     {"changed", "set {s} to keep {d}", "/shows/"},
	"show.followed":         {"changed", "turned on new episodes of {s}", "/shows/"},
	"show.unfollowed":       {"changed", "turned off new episodes of {s}", "/shows/"},
	"show.kept":             {"changed", "chose to get {d} of {s} and always keep it", "/shows/"},
	"show.unkept":           {"changed", "stopped always keeping {d} of {s}", "/shows/"},
	"show.wanted":           {"changed", "chose to get {d} of {s}", "/shows/"},
	"show.unwanted":         {"changed", "chose not to get {d} of {s}", "/shows/"},

	"request.withdrawn": {"withdrawn", "took back a request for {s}", "/requests"},

	"user.signed_in":             {"signed_in", "signed in", "/settings/users"},
	"user.signed_out":            {"signed_in", "signed out", "/settings/users"},
	"user.created":               {"account", "added the user {s}", "/settings/users"},
	"user.deleted":               {"account", "removed the user {s}", "/settings/users"},
	"user.role_changed":          {"account", "changed the role of {s}: {d}", "/settings/users"},
	"user.disabled":              {"account", "turned off sign-in{of}", "/settings/users"},
	"user.enabled":               {"account", "turned on sign-in{of}", "/settings/users"},
	"user.password_reset":        {"account", "set a new password{of}", "/settings/users"},
	"user.password_changed":      {"account", "changed their password", "/settings/users"},
	"user.two_factor_on":         {"account", "turned on two-step sign-in", "/settings/users"},
	"user.two_factor_off":        {"account", "turned off two-step sign-in{of}", "/settings/users"},
	"user.unlocked":              {"account", "ended the wait after wrong passwords for {s}", "/settings/users"},
	"user.recovery_key_used":     {"account", "used a recovery key to sign in", "/settings/users"},
	"user.recovery_keys_renewed": {"account", "got new recovery keys", "/settings/users"},
	"user.key_added":             {"account", "made the API key {d}", "/settings/users"},
	"user.key_removed":           {"account", "deleted the API key {d}", "/settings/users"},
	"user.details_changed":       {"account", "changed the {d}{of}", "/settings/users"},
	"user.requests_changed":      {"account", "changed the request settings{of}", "/settings/users"},

	"integration.added":           {"settings", "added the service {s}", "/settings/services"},
	"integration.changed":         {"settings", "changed the service {s}", "/settings/services"},
	"integration.removed":         {"settings", "removed the service {s}", "/settings/services"},
	"integration.reordered":       {"settings", "changed the order of services", "/settings/services"},
	"integration.notices_changed": {"settings", "changed what {s} sends", "/settings/services/notifications"},
	"bazarr.key_changed":          {"settings", "replaced the key that Bazarr uses", "/settings/services/subtitles"},
	"profile.added":               {"settings", "added the quality profile {s}", "/settings/profiles"},
	"profile.changed":             {"settings", "changed the quality profile {s}", "/settings/profiles"},
	"profile.removed":             {"settings", "deleted the quality profile {s}", "/settings/profiles"},
	"profile.reset":               {"settings", "reset the quality profile {s}", "/settings/profiles"},
	"profile.restored":            {"settings", "restored the original quality profiles", "/settings/profiles"},
	"import.started":              {"added", "started importing {d} from {s}", "/settings/import"},
	"app_backup.settings_changed": {"settings", "changed the backup settings", "/settings/backups"},
	"app_backup.restored":         {"settings", "restored a backup of Cachearr", "/settings/backups"},
	"release.allowed":             {"settings", "allowed a release again: {s}", "/blacklist"},
	"settings.library_changed":    {"settings", "changed the library settings", "/settings"},
	"settings.requests_changed":   {"settings", "changed the request settings", "/settings/requests"},
	"settings.lists_changed":      {"settings", "changed which lists there are", "/settings/lists"},
	"settings.timing_changed":     {"settings", "changed the timing settings", "/settings/timing"},
	"settings.health_changed":     {"settings", "changed the file check settings", "/files"},
	"settings.appearance_changed": {"settings", "changed the default theme", "/settings/theme"},
	"settings.home_changed":       {"settings", "changed what Home shows", "/settings/home"},
	"settings.inbox_changed":      {"settings", "changed what the Notifications page shows", "/settings/services/notifications"},
	"settings.reach_changed":      {"settings", "changed where the API and MCP server can be used from", "/settings/users"},
	"settings.proxies_changed":    {"settings", "changed the trusted proxies", "/settings/users"},
	"skin.shared":                 {"settings", "shared the skin {s} with everyone", "/profile/theme"},
	"skin.changed":                {"settings", "changed the shared skin {s}", "/profile/theme"},
	"skin.removed":                {"settings", "deleted the shared skin {s}", "/profile/theme"},
	"settings.address_changed":    {"settings", "changed Cachearr's address", "/settings/services/notifications"},
}

// did tells what a person did, if it's something people can be told about.
// Actions lists the actions that are described with a word, as "removed" is for "movie.removed".
func Actions(word string) []string {
	out, word := []string{}, strings.ToLower(word)
	if len(word) < 4 { // "the" and "of" say nothing
		return out
	}
	for a, d := range deeds {
		_, name, _ := strings.Cut(a, ".")
		if slices.Contains(strings.Split(name, "_"), word) || slices.Contains(strings.Fields(strings.ToLower(d.say)), word) {
			out = append(out, a)
		}
	}
	slices.Sort(out)
	return out
}

func did(e event) []item {
	d, ok := deeds[e.action]
	if !ok || e.actor == events.System {
		return nil
	}
	of := ""
	if e.subject != e.actor {
		of = " for " + e.whom()
	}
	if strings.HasSuffix(d.path, "s/") {
		d.path += e.ref + e.place()
	}
	return []item{{kind: d.kind, title: e.who() + " " + strings.NewReplacer("{s}", e.whom(), "{d}", e.detail, "{of}", of).Replace(d.say), path: d.path, doer: e.actor}}
}

// who is the name of whoever did it, or their username.
func (e *event) who() string {
	if e.actorName != "" {
		return e.actorName
	}
	return e.actor
}

func (e *event) whom() string {
	if e.subjectName != "" {
		return e.subjectName
	}
	return e.subject
}

// origin says who a title is there for, as in "Requested by Sam" or "Added by Kim".
func origin(ctx context.Context, tx *sql.Tx, title string) (string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT DISTINCT COALESCE(NULLIF(u.name,''),u.username) FROM requests r JOIN users u ON u.id=r.user_id WHERE r.title_id=? AND r.status='approved' ORDER BY r.created_at", title)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return "", err
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if n := len(names); n > 1 {
		return "Requested by " + strings.Join(names[:n-1], ", ") + " and " + names[n-1], nil
	} else if n == 1 {
		return "Requested by " + names[0], nil
	}
	var who string
	err = tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT COALESCE(NULLIF(actor_name,''),(SELECT NULLIF(name,'') FROM users WHERE username=actor),actor) FROM events WHERE ref=? AND action IN ('movie.added','show.added','movie.imported','show.imported') ORDER BY id DESC LIMIT 1),'')", title).Scan(&who)
	if who == "" || err != nil {
		return "", err
	}
	return "Added by " + who, nil
}
