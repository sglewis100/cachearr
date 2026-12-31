package integrations

import (
	"testing"
	"time"

	"cachearr/internal/adapter"
)

func TestDue(t *testing.T) {
	now := time.Now()
	for _, x := range []struct {
		state adapter.State
		ago   time.Duration
		on    bool
		want  bool
	}{{adapter.OK, 5 * time.Minute, true, false}, {adapter.OK, 15 * time.Minute, true, true}, {adapter.Failed, 5 * time.Minute, true, true}, {adapter.Failed, time.Minute, true, false}, {adapter.Failed, time.Hour, false, false}} {
		i := &Integration{Enabled: x.on, Health: adapter.Health{State: x.state}, CheckedAt: now.Add(-x.ago).Unix()}
		if i.due(now, 5*time.Minute) != x.want {
			t.Errorf("%+v", x)
		}
	}
}
