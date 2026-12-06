package github

import (
	"testing"
	"time"
)

func TestItemNeedsValues(t *testing.T) {
	t0 := time.Unix(1000, 0)
	t1 := time.Unix(2000, 0)
	prior := map[string]ProjectItem{
		"a": {Id: "a", UpdatedAt: t0},
		"b": {Id: "b", UpdatedAt: t1},
	}
	cases := []struct {
		name string
		id   string
		upd  time.Time
		want bool
	}{
		{"unchanged → reuse", "a", t0, false},
		{"advanced → refetch", "a", t1, true},
		{"older-or-equal → reuse", "b", t0, false},
		{"new item → fetch", "c", t1, true},
		{"new item, zero prior → fetch", "z", time.Time{}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := itemNeedsValues(c.id, c.upd, prior); got != c.want {
				t.Fatalf("itemNeedsValues(%q, %v) = %v, want %v", c.id, c.upd, got, c.want)
			}
		})
	}
}
