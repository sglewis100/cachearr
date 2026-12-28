package arr

import (
	"slices"
	"testing"

	"cachearr/internal/library"
	"cachearr/internal/release"
)

func TestDifferences(t *testing.T) {
	turn := 0
	words := func(app string, a, b map[int64]seen) (out []string) {
		for _, m := range differences(app, a, b, &turn) {
			body := m["body"].(o)
			r := body["resource"].(o)
			x := m["name"].(string) + " " + body["action"].(string) + " " + r["title"].(string)
			if r["episodesChanged"].(bool) {
				x += " episodes"
			}
			out = append(out, x)
		}
		return
	}
	a := map[int64]seen{1: {"A", "1/a", 2000}, 2: {"B", "2/b", 2001}}
	for _, c := range []struct {
		app  string
		now  map[int64]seen
		want []string
	}{
		{"radarr", a, nil},
		{"radarr", map[int64]seen{1: {"A", "3/a", 2000}, 2: a[2]}, []string{"movie updated A"}},
		{"radarr", map[int64]seen{2: a[2]}, []string{"movie deleted A"}},
		{"sonarr", map[int64]seen{1: {"A", "3/a", 2000}, 2: a[2]}, []string{"series updated A episodes"}},
		{"sonarr", map[int64]seen{1: {"New", "1/a", 2000}, 2: a[2]}, []string{"series updated New"}},
		{"sonarr", map[int64]seen{1: a[1], 2: a[2], 3: {"C", "4/c", 2002}}, []string{"series updated C", "series updated C episodes"}},
	} {
		if got := words(c.app, a, c.now); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.app, got, c.want)
		}
	}
}

func TestFile(t *testing.T) {
	name := func(title, original string) (string, string, int) {
		f := file(library.Video{ID: 1, Path: "/a.mkv", Release: title}, release.Parse(title), original)
		return f["quality"].(o)["quality"].(o)["name"].(string), f["mediaInfo"].(o)["videoCodec"].(string), len(f["languages"].([]o))
	}
	if q, c, n := name("Film 2008 1080p BluRay x265-GRP", "en"); q != "Bluray-1080p" || c != "x265" || n != 1 {
		t.Error(q, c, n)
	}
	if q, _, n := name("Film.2008-GRP", ""); q != "Unknown" || n != 0 {
		t.Error(q, n)
	}
	if x := spoken("ja").(o)["name"]; x != "Japanese" {
		t.Error(x)
	}
}
