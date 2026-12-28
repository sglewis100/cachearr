// Package fake imitates the three debrid services for tests and local development.
// The key decides the reply: good, expiring, expired, free, limited, down, garbage, slow, blocked.
// Any other key is refused.
package fake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func Handler() http.Handler {
	m := http.NewServeMux()
	common := func(w http.ResponseWriter, r *http.Request, key string) bool {
		switch key {
		case "limited":
			w.WriteHeader(429)
			w.Write([]byte("{}"))
		case "down":
			w.WriteHeader(503)
			w.Write([]byte("<html>busy</html>"))
		case "garbage":
			w.Write([]byte("<html>hello</html>"))
		case "slow":
			select {
			case <-r.Context().Done():
			case <-time.After(30 * time.Second):
			}
		case "redirect":
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
		default:
			return false
		}
		return true
	}
	send := func(w http.ResponseWriter, code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(v)
	}
	until := func(key string) time.Time {
		return time.Now().Add(map[string]time.Duration{"good": 90 * 24 * time.Hour, "expiring": 3 * 24 * time.Hour, "expired": -24 * time.Hour}[key])
	}
	key := func(r *http.Request) string { return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") }
	known := func(k string) bool { return k == "good" || k == "expiring" || k == "expired" || k == "free" }
	type obj = map[string]any
	m.HandleFunc("GET /v1/api/user/me", func(w http.ResponseWriter, r *http.Request) {
		k := key(r)
		if common(w, r, k) {
			return
		}
		if !known(k) {
			send(w, 403, obj{"success": false, "error": "BAD_TOKEN", "detail": "bad", "data": nil})
			return
		}
		plan := 2
		if k == "free" {
			plan = 0
		}
		send(w, 200, obj{"success": true, "error": nil, "data": obj{"plan": plan, "email": "private@example.com", "premium_expires_at": until(k).UTC().Format(time.RFC3339)}})
	})
	m.HandleFunc("GET /rest/1.0/user", func(w http.ResponseWriter, r *http.Request) {
		k := key(r)
		switch {
		case common(w, r, k):
		case k == "blocked":
			send(w, 403, obj{"error": "ip_not_allowed", "error_code": 22})
		case !known(k):
			send(w, 401, obj{"error": "bad_token", "error_code": 8})
		case k == "free":
			send(w, 200, obj{"type": "free", "email": "private@example.com", "expiration": "1970-01-01T00:00:00.000Z"})
		default:
			send(w, 200, obj{"type": "premium", "email": "private@example.com", "expiration": until(k).UTC().Format("2006-01-02T15:04:05.000Z")})
		}
	})
	m.HandleFunc("GET /v4/user", func(w http.ResponseWriter, r *http.Request) {
		k := key(r)
		switch {
		case common(w, r, k):
		case k == "blocked":
			send(w, 200, obj{"status": "error", "error": obj{"code": "AUTH_BLOCKED", "message": "new location"}})
		case !known(k):
			send(w, 200, obj{"status": "error", "error": obj{"code": "AUTH_BAD_APIKEY", "message": "bad"}})
		case k == "free":
			send(w, 200, obj{"status": "success", "data": obj{"user": obj{"isPremium": false, "premiumUntil": 0}}})
		default: // the documentation shows this number as text
			send(w, 200, obj{"status": "success", "data": obj{"user": obj{"isPremium": true, "email": "private@example.com", "premiumUntil": fmt.Sprint(until(k).Unix())}}})
		}
	})
	m.HandleFunc("GET /elsewhere", func(w http.ResponseWriter, r *http.Request) { panic("the key was carried through a redirect") })
	return m
}
