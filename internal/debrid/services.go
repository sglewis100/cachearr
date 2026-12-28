package debrid

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"cachearr/internal/adapter"
)

func checkTorBox(ctx context.Context, c *client) adapter.Health {
	var r struct {
		Success bool            `json:"success"`
		Error   json.RawMessage `json:"error"`
		Data    *struct {
			Plan    int    `json:"plan"`
			Expires string `json:"premium_expires_at"`
		} `json:"data"`
	}
	status, err := c.get(ctx, "/v1/api/user/me?settings=false", &r)
	if status == http.StatusForbidden || strings.Contains(string(r.Error), "BAD_TOKEN") || strings.Contains(string(r.Error), "NO_AUTH") {
		return c.badKey()
	}
	if h, bad := c.problem(status, err); bad {
		return h
	}
	if !r.Success || r.Data == nil {
		return failed("TorBox refused the request.", "Check your account on torbox.app, then test again.")
	}
	plan, known := map[int]string{0: "Free", 1: "Essential", 2: "Pro", 3: "Standard"}[r.Data.Plan]
	if !known {
		plan = "Unknown plan"
	}
	h := c.account(plan, r.Data.Plan != 0, parseTime(r.Data.Expires), time.Now())
	if r.Data.Plan == 0 { // the free plan works, with tight limits
		h.State, h.Message, h.Fix, h.ExpiresAt = adapter.Warning, "Connected, but the free plan allows very few items.", "A paid TorBox plan is recommended.", 0
	}
	return h
}

func checkRealDebrid(ctx context.Context, c *client) adapter.Health {
	var r struct {
		Type       string `json:"type"`
		Expiration string `json:"expiration"`
		Error      string `json:"error"`
		ErrorCode  int    `json:"error_code"`
	}
	status, err := c.get(ctx, "/rest/1.0/user", &r)
	switch r.ErrorCode {
	case 8: // bad token
		return c.badKey()
	case 9, 14, 15, 22: // permission denied, account locked, not activated, address not allowed
		return failed("Real-Debrid refused access to this account.", "Sign in at real-debrid.com to check the account. Real-Debrid also blocks some VPN and server addresses.")
	}
	if h, bad := c.problem(status, err); bad {
		return h
	}
	if status != http.StatusOK || r.Type == "" {
		return failed("Real-Debrid refused the request.", "Check your account on real-debrid.com, then test again.")
	}
	plan := "Free"
	if r.Type == "premium" {
		plan = "Premium"
	}
	return c.account(plan, r.Type == "premium", parseTime(r.Expiration), time.Now())
}

func checkAllDebrid(ctx context.Context, c *client) adapter.Health {
	var r struct {
		Status string `json:"status"`
		Error  struct {
			Code string `json:"code"`
		} `json:"error"`
		Data struct {
			User *struct {
				Premium bool        `json:"isPremium"`
				Trial   bool        `json:"isTrial"`
				Until   json.Number `json:"premiumUntil"`
			} `json:"user"`
		} `json:"data"`
	}
	status, err := c.get(ctx, "/v4/user", &r)
	switch r.Error.Code {
	case "AUTH_BAD_APIKEY", "AUTH_MISSING_APIKEY":
		return c.badKey()
	case "AUTH_BLOCKED":
		return failed("AllDebrid blocked this new location or device.", "AllDebrid has probably emailed you a confirmation. Approve it, then test again.")
	case "AUTH_USER_BANNED":
		return failed("AllDebrid has banned this account.", "Contact AllDebrid support.")
	case "MAINTENANCE":
		return failed("AllDebrid is down for maintenance.", "Nothing to change here. Cachearr will check again by itself.")
	}
	if h, bad := c.problem(status, err); bad {
		return h
	}
	if r.Status != "success" || r.Data.User == nil {
		return failed("AllDebrid refused the request.", "Check your account on alldebrid.com, then test again.")
	}
	u := r.Data.User
	plan := "Free"
	if u.Premium {
		plan = "Premium"
		if u.Trial {
			plan = "Trial"
		}
	}
	var until time.Time
	if n, err := u.Until.Int64(); err == nil && n > 0 {
		until = time.Unix(n, 0)
	}
	return c.account(plan, u.Premium, until, time.Now())
}

func parseTime(s string) time.Time {
	for _, f := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(f, s); err == nil {
			return t
		}
	}
	return time.Time{}
}
