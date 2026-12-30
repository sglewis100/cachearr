package library

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"cachearr/internal/adapter"
)

type told struct {
	adapter.Service
	wide []string
	libs []adapter.MediaLibrary
	err  error
}

func (x told) Inspect(context.Context) ([]string, []adapter.MediaLibrary, error) {
	return x.wide, x.libs, x.err
}

func TestInspectOneServer(t *testing.T) {
	c := Settings{Folder: "/library/movies", Shows: "/library/shows"}
	ask := func(x told, c Settings) ServerSetup {
		out := ServerSetup{Wide: []string{}, Libraries: []RiskyLibrary{}}
		inspect(t.Context(), x, c, &out)
		return out
	}
	// Another library's settings don't matter, and a folder above ours covers it.
	got := ask(told{wide: []string{"W"}, libs: []adapter.MediaLibrary{
		{Name: "Films", Folders: []string{"/library/movies/"}, Risky: []string{"A"}},
		{Name: "Home videos", Folders: []string{"/home", "/library/movies-old"}, Risky: []string{"B"}},
	}}, c)
	if want := (ServerSetup{Movies: true, Wide: []string{"W"}, Libraries: []RiskyLibrary{{"Films", []string{"A"}}}}); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
	if got = ask(told{libs: []adapter.MediaLibrary{{Name: "All", Folders: []string{"/library"}}}}, c); !got.Movies || !got.Shows || len(got.Libraries) > 0 {
		t.Errorf("%+v", got)
	}
	if got = ask(told{}, Settings{Folder: "/library/movies"}); got.Movies || !got.Shows {
		t.Errorf("unused folder: %+v", got)
	}
	mixed := told{libs: []adapter.MediaLibrary{{Name: "TV", Folders: []string{"/library/shows"}, Order: adapter.ByTVDB}, {Name: "Films", Folders: []string{"/library/movies"}, Order: adapter.ByTVDB}, {Name: "New", Folders: []string{"/library/shows"}}}}
	out := ServerSetup{Order: adapter.ByTMDB}
	if inspect(t.Context(), mixed, c, &out); !reflect.DeepEqual(out.Orders, []OtherOrder{{"TV", adapter.ByTVDB}}) {
		t.Errorf("another order: %+v", out.Orders)
	}
	out = ServerSetup{Order: adapter.ByTVDB}
	if inspect(t.Context(), mixed, c, &out); len(out.Orders) > 0 {
		t.Errorf("the same order: %+v", out.Orders)
	}
	if got = ask(told{err: errors.New("no")}, c); got.Error != "no" {
		t.Errorf("%+v", got)
	}
}
