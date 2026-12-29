package library

import (
	"errors"
	"slices"
	"testing"

	"cachearr/internal/fake"
	"cachearr/internal/integrations"
)

func TestChooseTitle(t *testing.T) {
	h := newHome(t)
	h.w.Set(func(w *fake.World) { w.Aliases = []string{"Open Show: The Series", "Відкрите шоу"} })
	x := h.addShow("new")
	if err := h.ChooseTitle(t.Context(), "sam", "shows", x.ID, "Made Up"); !errors.As(err, new(integrations.FieldErrors)) {
		t.Error("only names TMDB has:", err)
	}
	if err := h.ChooseTitle(t.Context(), "sam", "shows", x.ID, "Open Show: The Series"); err != nil {
		t.Fatal(err)
	}
	check := func(when string) {
		t.Helper()
		d := h.see(x.ID)
		if d.Info.Title != "Open Show: The Series" || d.Info.Listed != "Open Show" || !slices.Contains(d.Info.Aliases, "Open Show") || d.Words != "Open Show: The Series" {
			t.Errorf("%s: %+v", when, d.Info)
		}
	}
	check("chosen")
	if _, err := h.RefreshShow(t.Context(), "sam", x.ID); err != nil {
		t.Fatal(err)
	}
	check("refreshed")
	h.w.Asked = nil
	h.hunt(x.ID, 1, 1, "")
	if len(h.w.Asked) == 0 || h.w.Asked[0] != "Open Show The Series S01E01" {
		t.Error(h.w.Asked)
	}
	if err := h.ChooseTitle(t.Context(), "sam", "shows", x.ID, "Open Show"); err != nil {
		t.Fatal(err)
	}
	if d := h.see(x.ID); d.Info.Title != "Open Show" || d.Info.Listed != "" {
		t.Errorf("%+v", d.Info)
	}
	m := h.add(bunny)
	if err := h.ChooseTitle(t.Context(), "sam", "movies", m.ID, "Open Show: The Series"); err != nil {
		t.Fatal(err)
	}
	if d := h.details(m.ID); d.Info.Title != "Open Show: The Series" || d.Info.Listed == "" {
		t.Errorf("%+v", d.Info)
	}
}
