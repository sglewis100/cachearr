package mdblist

import (
	"slices"
	"testing"
)

func TestGenresHaveOneName(t *testing.T) {
	got := names([]byte(`["sci-fi","science-fiction","anime","anime-isekai","tv-movie",{"title":"Talk-Show"},"talk",null]`))
	if !slices.Equal(got, []string{"Science Fiction", "Anime", "TV Movie", "Talk"}) {
		t.Fatal(got)
	}
}
