package api

import (
	"strings"
	"testing"
)

func TestTasksPage(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	admin.want(200, "POST", "/api/integrations", o{"type": "torbox", "values": o{"api_key": "good"}})
	full, _ := a.user(admin, "fay", "full")
	full.want(403, "GET", "/api/tasks", nil)
	full.want(403, "POST", "/api/tasks/services/run", nil)
	for _, id := range []string{"wanted-movies", "backups", "upgrades", "app-backups", "nothing"} {
		admin.want(404, "POST", "/api/tasks/"+id+"/run", nil)
	}
	_, text := admin.do("GET", "/api/tasks", nil)
	if strings.Count(text, `"now":true`) < 4 || !strings.Contains(text, `"id":"services"`) || !strings.Contains(text, `"when":"Off"`) {
		t.Error(text)
	}
	admin.want(200, "POST", "/api/tasks/services/run", nil)
	if _, text := admin.do("GET", "/api/tasks", nil); !strings.Contains(text, `"All 1 working"`) && !strings.Contains(text, `"running":true`) {
		t.Error(text)
	}
}
