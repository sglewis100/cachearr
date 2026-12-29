package library

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"cachearr/internal/db"
	"cachearr/internal/release"
)

func TestWeek(t *testing.T) {
	d, err := db.Open(t.Context(), filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	d.SetMaxOpenConns(1)
	place, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip(err)
	}
	now := time.Date(2026, 11, 3, 0, 30, 0, 0, place) // two days after the clocks went back
	s := &Service{db: d, Now: func() time.Time { return now }}
	if err := save(t.Context(), d, "health", HealthSettings{Backups: noBackups}); err != nil {
		t.Fatal(err)
	}
	on := func(day, hour int) int64 { return time.Date(2026, 11, day, hour, 0, 0, 0, place).Unix() }
	came := func(at int64, show bool, id string, n int, backup bool, size int64) {
		t.Helper()
		if err := arrive(t.Context(), d, at, show, id, release.Ref{Season: 1, Number: n}, backup, size); err != nil {
			t.Fatal(err)
		}
	}
	came(on(-9, 12), false, "A", 0, false, 5) // long ago, so what follows replaces it
	came(on(1, 23), false, "A", 0, false, 40)
	came(on(1, 23), false, "A", 0, true, 45)
	came(on(1, 23), false, "A", 0, true, 47)
	came(on(3, 0), false, "B", 0, true, 6) // a backup isn't a first file
	came(on(3, 0), false, "B", 0, false, 7)
	came(on(-4, 23), false, "C", 0, false, 9) // an hour too old: October 27
	came(on(2, 0), true, "S", 1, false, 1)
	came(on(2, 23), true, "S", 1, false, 0) // a backup took over
	came(on(2, 23), true, "S", 2, false, 4)
	got, err := s.Week(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 7 || got[0].Date != "2026-10-28" || got[6].Date != "2026-11-03" {
		t.Fatalf("%+v", got)
	}
	want := map[string]Day{
		"2026-11-01": {Movies: Tally{0, 1, 40, 92}},
		"2026-11-02": {Shows: Tally{2, 1, 5, 0}},
		"2026-11-03": {Movies: Tally{1, 0, 7, 6}},
	}
	for _, x := range got {
		w := want[x.Date]
		w.Date = x.Date
		if !reflect.DeepEqual(x, w) {
			t.Errorf("got %+v, want %+v", x, w)
		}
	}
}
