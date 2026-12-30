package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestSkins(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	sam, _ := a.user(admin, "sam", "readonly")
	pat, _ := a.user(admin, "pat", "readonly")
	set := func(bg string) o {
		return o{"bg": bg, "surface": "#ffffff", "raised": "#eeeeee", "line": "#cccccc", "text": "#000000", "muted": "#333333", "accent": "#003fa8", "onAccent": "#ffffff", "good": "#0b4d28", "warn": "#6b3800", "bad": "#8f1410", "logoStandby": "#000000", "logoLinked": "#003fa8"}
	}
	skin := func(name string, shared bool) o {
		return o{"name": name, "shared": shared, "day": set("#fafafa"), "night": set("#101010")}
	}
	id := sam.want(200, "POST", "/api/skins", skin(" My  skin ", false))["id"].(string)
	if _, x := sam.do("GET", "/api/skins", nil); !strings.Contains(x, `"name":"My skin"`) || !strings.Contains(x, `"mine":true`) {
		t.Error(x)
	}
	// A color is a color, and nothing else.
	for _, v := range []string{"red", "#fff", "#FFFFFF", "url(x)", "#000000;x", ""} {
		bad := skin("x", false)
		bad["day"].(o)["bg"] = v
		sam.want(422, "POST", "/api/skins", bad)
	}
	extra := skin("x", false)
	extra["day"].(o)["css"] = "x"
	sam.want(400, "POST", "/api/skins", extra)
	sam.want(422, "POST", "/api/skins", skin("", false))
	sam.want(422, "POST", "/api/skins", skin("x", true)) // only an admin shares

	// It's private.
	for _, b := range []*browser{pat, admin} {
		if _, x := b.do("GET", "/api/skins", nil); x != "[]" && x != "[]\n" {
			t.Error(x)
		}
		b.want(404, "PUT", "/api/skins/"+id, skin("x", false))
		b.want(404, "DELETE", "/api/skins/"+id, nil)
		b.want(422, "PUT", "/api/me/appearance", o{"mode": "auto", "skin": id})
	}
	sam.want(200, "PUT", "/api/me/appearance", o{"mode": "auto", "skin": id})
	admin.want(422, "PUT", "/api/settings/appearance", o{"mode": "auto", "skin": id})

	// A shared one can be everyone's, and the default. The sign-in page then knows its colors.
	all := admin.want(200, "POST", "/api/skins", skin("Ours", true))["id"].(string)
	pat.want(200, "PUT", "/api/me/appearance", o{"mode": "day", "skin": all})
	pat.want(404, "PUT", "/api/skins/"+all, skin("x", true))
	admin.want(200, "PUT", "/api/settings/appearance", o{"mode": "auto", "skin": all})
	if _, x := (&browser{a, &http.Client{}}).do("GET", "/api/status", nil); !strings.Contains(x, "#fafafa") || strings.Contains(x, "admin") {
		t.Error(x)
	}
	admin.want(409, "DELETE", "/api/skins/"+all, nil)
	admin.want(409, "PUT", "/api/skins/"+all, skin("Ours", false))
	admin.want(200, "PUT", "/api/skins/"+all, skin("Ours too", true))
	admin.want(200, "PUT", "/api/settings/appearance", o{"mode": "auto", "skin": "slate"})
	admin.want(200, "DELETE", "/api/skins/"+all, nil)
	if x := pat.want(200, "GET", "/api/me", nil); x["skin"] != "" || x["mode"] != "day" {
		t.Error(x)
	}
	for range skinMost - 1 {
		sam.want(200, "POST", "/api/skins", skin("More", false))
	}
	sam.want(409, "POST", "/api/skins", skin("Too many", false))
}
