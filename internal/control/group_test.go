package control_test

import (
	"slices"
	"testing"

	"github.com/Harville-Labs/hatch/internal/control"
)

func TestAGroupUsesFreeMachinesThenGrowsThenQueues(t *testing.T) {
	busy, busier := control.Member{Name: "busy", Awake: true, Tasks: 1}, control.Member{Name: "busier", Awake: true, Tasks: 3}
	silent, failed := control.Member{Name: "silent", Awake: true, Silent: true}, control.Member{Name: "failed", Awake: true, Failed: true}
	free, asleep := control.Member{Name: "free", Awake: true}, control.Member{Name: "asleep"}
	for name, tc := range map[string]struct {
		members []control.Member
		grow    bool
		want    []string
	}{
		"empty":       {nil, true, []string{"new"}},
		"every kind":  {[]control.Member{silent, failed, busier, asleep, busy, free}, true, []string{"free", "asleep", "failed", "new", "busy", "busier", "silent"}},
		"at its size": {[]control.Member{busier, busy}, false, []string{"busy", "busier"}},
	} {
		t.Run(name, func(t *testing.T) {
			var got []string
			for _, m := range control.Place(tc.members, tc.grow) {
				if m == nil {
					got = append(got, "new")
					continue
				}
				got = append(got, string(m.Name))
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("Place = %v, want %v", got, tc.want)
			}
		})
	}
}
