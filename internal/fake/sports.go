package fake

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// Poster is a small picture of one color.
func Poster(w, h int, c color.Color) []byte {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	png.Encode(&b, m)
	return b.Bytes()
}

// SportEvent describes one as Sportarr does.
func SportEvent(league, id, name, day, start, home, away string) map[string]any {
	e := map[string]any{"league": league, "shortId": id, "name": name, "broadcastDate": day, "seasonName": day[:4], "status": "scheduled"}
	if start != "" {
		e["scheduledStart"], e["broadcastTimezone"] = day+"T"+start+":00Z", "America/New_York"
	}
	if home != "" {
		e["homeTeamName"], e["awayTeamName"] = home, away
	}
	return e
}

func (w *World) sports(on func(string, string, func(*http.Request) bool, func(http.ResponseWriter, *http.Request)), send func(http.ResponseWriter, int, any)) {
	type obj = map[string]any
	leagues := []obj{
		{"shortId": "lg-000079", "name": "UFC", "sportName": "Combat", "isActive": true, "alternateNames": []string{"Ultimate Fighting Championship"}},
		{"shortId": "lg-000080", "name": "WWE", "sportName": "Combat", "isActive": true},
		{"shortId": "lg-000060", "name": "MLB", "sportName": "Baseball", "isActive": true, "alternateNames": []string{"Major League Baseball", "UUID:1"}},
		{"shortId": "lg-000028", "name": "NHL", "sportName": "Hockey", "isActive": true},
	}
	page := func(rw http.ResponseWriter, r *http.Request, list []obj) {
		n, _ := strconv.Atoi(r.URL.Query().Get("page"))
		size, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
		from := min((n-1)*size, len(list))
		send(rw, 200, obj{"items": append([]obj{}, list[from:min(from+size, len(list))]...), "total": len(list)})
	}
	on("sportarr", "GET /logo.png", nil, func(rw http.ResponseWriter, r *http.Request) {
		w.AskedSports = append(w.AskedSports, "logo")
		rw.Write(Poster(200, 200, color.RGBA{200, 30, 30, 255}))
	})
	on("sportarr", "GET /poster.png", nil, func(rw http.ResponseWriter, r *http.Request) {
		w.AskedSports = append(w.AskedSports, "poster")
		rw.Write(Poster(200, 300, color.RGBA{30, 90, 200, 255}))
	})
	on("sportarr", "GET /api/public/v1/leagues", nil, func(rw http.ResponseWriter, r *http.Request) {
		w.AskedSports = append(w.AskedSports, "leagues")
		var out []obj
		for _, l := range leagues {
			l["logoUrl"] = "http://" + r.Host + "/logo.png"
			out = append(out, l)
		}
		page(rw, r, out)
	})
	on("sportarr", "GET /api/public/v1/leagues/{id}/teams", nil, func(rw http.ResponseWriter, r *http.Request) {
		w.AskedSports = append(w.AskedSports, "teams")
		page(rw, r, w.teams(func(e obj) bool { return e["league"] == r.PathValue("id") }))
	})
	on("sportarr", "GET /api/public/v1/search", nil, func(rw http.ResponseWriter, r *http.Request) {
		w.AskedSports = append(w.AskedSports, "search")
		out := []obj{}
		for _, t := range w.teams(func(obj) bool { return true }) {
			if strings.Contains(strings.ToLower(t["name"].(string)), strings.ToLower(r.URL.Query().Get("q"))) {
				t["entityType"] = "team"
				out = append(out, t)
			}
		}
		send(rw, 200, obj{"results": out})
	})
	on("sportarr", "GET /api/public/v1/events", nil, func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		w.AskedSports = append(w.AskedSports, "events "+q.Get("league")+" "+q.Get("team")+" "+q.Get("from")+" "+q.Get("to"))
		out := []obj{}
		for _, e := range w.Schedule {
			day := e["broadcastDate"].(string)
			team := q.Get("team")
			if l := q.Get("league"); l != "" && e["league"] != l || q.Get("from") != "" && day < q.Get("from") || q.Get("to") != "" && day > q.Get("to") ||
				team != "" && e["homeTeamName"] != team && e["awayTeamName"] != team {
				continue
			}
			for _, l := range leagues {
				if l["shortId"] == e["league"] {
					e["leagueName"] = l["name"]
				}
			}
			if e["poster"] != nil {
				e["posterUrl"] = "http://" + r.Host + "/poster.png"
			}
			out = append(out, e)
		}
		slices.SortStableFunc(out, func(a, b obj) int { return strings.Compare(a["broadcastDate"].(string), b["broadcastDate"].(string)) })
		if q.Get("order") == "desc" {
			slices.Reverse(out)
		}
		page(rw, r, out)
	})
}

// teams lists those in the schedule. Their ID is their name.
func (w *World) teams(ok func(map[string]any) bool) []map[string]any {
	seen, out := map[string]bool{}, []map[string]any{}
	for _, e := range w.Schedule {
		for _, side := range []string{"homeTeamName", "awayTeamName"} {
			if name, _ := e[side].(string); name != "" && ok(e) && !seen[name] {
				seen[name] = true
				out = append(out, map[string]any{"shortId": name, "name": name})
			}
		}
	}
	return out
}
