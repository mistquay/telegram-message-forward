package admin

import (
	"testing"
	"time"
)

func TestSessionNeedsTouch(t *testing.T) {
	now := time.Now()
	recent := now.Add(-10 * time.Second)
	old := now.Add(-2 * time.Minute)
	cases := []struct {
		last *time.Time
		want bool
	}{{nil, true}, {&recent, false}, {&old, true}}
	for _, c := range cases {
		if got := (&Session{LastUsedAt: c.last}).NeedsTouch(now); got != c.want {
			t.Fatalf("NeedsTouch(%v) = %v, want %v", c.last, got, c.want)
		}
	}
}
