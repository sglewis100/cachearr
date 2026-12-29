package release

import (
	"slices"
	"testing"
)

func TestOtherNames(t *testing.T) {
	for _, x := range []struct {
		title   string
		aliases []string
		want    []string
	}{
		{"Law & Order: Special Victims Unit", []string{"La Ley y el Orden: UVE", "Law & Order: Unidade de Vítimas Especiais (SVU)", "Lei & Ordem: UVE", "Law and Order: New York", "New York : Unité spéciale", "로 앤 오더", "Law & Order: SVU", "Law and Order Special Victims Unit", "Law and Order SVU"}, []string{"Law & Order: SVU", "Law and Order: New York"}},
		{"3 Body Problem", []string{"El problema de los tres cuerpos", "The Three-Body Problem", "Three Body Problem"}, []string{"The Three-Body Problem"}},
		{"Andor", []string{"Star Wars: Andor"}, nil},
		{"Family Guy", []string{"Keluarga Pria", "", "!"}, nil},
		{"Doctor Who", []string{"Docteur Who", "Doctor Who: The Giggle"}, []string{"Docteur Who"}},
		{"A Long Good Name", []string{"Long Good", "Good Name", "LGN", "Long", "Name"}, []string{"Long Good", "Good Name", "LGN"}},
		{"", []string{"Anything"}, nil},
	} {
		if got := OtherNames(x.title, x.aliases); !slices.Equal(got, x.want) {
			t.Errorf("%s: %q", x.title, got)
		}
	}
}

func TestFullNames(t *testing.T) {
	aliases := []string{"星际旅行：动画系列", "Star Trek - Die Abenteuer des Raumschiff Enterprise", "Star Trek: The Animated Adventures", "The Animated Adventures of Gene Roddenberry's Star Trek", "Star Trek: The Animated Series", "Star Trek TAS"}
	if got := FullNames("Star Trek", aliases); !slices.Equal(got, []string{"Star Trek: The Animated Series", "Star Trek TAS"}) {
		t.Error(got)
	}
	if got := FullNames("Andor", []string{"Star Wars: Andor", "Andor"}); len(got) != 0 {
		t.Error(got)
	}
}
