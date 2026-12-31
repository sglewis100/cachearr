package timing

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"cachearr/internal/db"
)

func TestTiming(t *testing.T) {
	d, err := db.Open(t.Context(), filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var none *Timing
	if none.For(Strike3) != 180*24*time.Hour || none.Number(Brake) != 20 {
		t.Error("the usual values")
	}
	x, err := New(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	told := 0
	x.Changed = func() { told++ }
	if err := x.Save(t.Context(), "sam", map[string]int{Pause: 90, Strike3: 30}); err != nil || told != 1 {
		t.Fatal(err, told)
	}
	if x.For(Pause) != 90*time.Minute || x.Number(Strike3) != 30 || x.For(Movie1) != 2*time.Hour {
		t.Error(x.Now())
	}
	if again, _ := New(t.Context(), d); again.For(Pause) != 90*time.Minute {
		t.Error("it wasn't kept")
	}
	var bad Bad
	if err := x.Save(t.Context(), "sam", map[string]int{Pause: 19, Strike3: 366, Strike1: 5, Strike2: 4}); !errors.As(err, &bad) || len(bad) != 3 || told != 1 {
		t.Error(err, bad)
	}
	if x.For(Pause) != 90*time.Minute {
		t.Error("a bad value was used")
	}
	for _, v := range Values {
		if v.Usual < v.Min || v.Usual > v.Max || v.Unit != "files" && v.Unit != "switch" && units[v.Unit] == 0 {
			t.Error(v)
		}
	}
}
