package control

import (
	"cmp"
	"slices"

	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

const groupAnnotation = "hatch.harville.dev/group"

// WithGroup returns sb marked as one of the machines start_task made for the
// group named group.
func WithGroup(sb *agentsv1beta1.Sandbox, group workspace.Name) *agentsv1beta1.Sandbox {
	sb = sb.DeepCopy()
	annotate(sb, groupAnnotation, string(group))
	return sb
}

// GroupOf names the group sb belongs to, or is empty.
func GroupOf(sb *agentsv1beta1.Sandbox) string { return sb.Annotations[groupAnnotation] }

// Member is a machine of a group and the tasks on it that haven't finished.
type Member struct {
	Name  workspace.Name
	Awake bool
	Tasks int
}

// Place orders where a group's next task may go, best first: a free machine
// that is awake, a free one that sleeps, a new machine, which is a nil
// Member and only offered when the group may grow, and then the busy ones by
// how much they have to do.
func Place(members []Member, grow bool) []*Member {
	sorted := slices.Clone(members)
	slices.SortFunc(sorted, func(a, b Member) int {
		return cmp.Or(cmp.Compare(a.Tasks, b.Tasks), compareAwake(a, b), cmp.Compare(a.Name, b.Name))
	})
	busy := slices.IndexFunc(sorted, func(m Member) bool { return m.Tasks > 0 })
	if busy < 0 {
		busy = len(sorted)
	}
	var order []*Member
	for i := range sorted {
		order = append(order, &sorted[i])
	}
	if grow {
		order = slices.Insert(order, busy, nil)
	}
	return order
}

func compareAwake(a, b Member) int {
	switch {
	case a.Awake == b.Awake:
		return 0
	case a.Awake:
		return -1
	}
	return 1
}
