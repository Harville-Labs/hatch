package control

import (
	"maps"
	"slices"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

// FleetWorkspace is what an operator sees of any User's workspace. It names
// each field it shows, so a field added to a Sandbox or to Workspace never
// reaches an operator by accident.
type FleetWorkspace struct {
	Name                string            `json:"name"`
	Owner               string            `json:"owner"`
	State               string            `json:"state"`
	Image               string            `json:"image"`
	Size                string            `json:"size,omitempty"`
	Limits              Amounts           `json:"limits"`
	Disk                string            `json:"disk"`
	GPU                 int64             `json:"gpu,omitempty"`
	Docker              bool              `json:"docker"`
	Desktop             bool              `json:"desktop"`
	Requested           bool              `json:"requested"`
	RemoteControl       []string          `json:"remoteControl,omitempty"`
	RemoteControlStatus map[string]string `json:"remoteControlStatus,omitempty"`
	CreatedAt           time.Time         `json:"createdAt"`
	ChangedAt           *time.Time        `json:"changedAt,omitempty"`
	ExpiresAt           *time.Time        `json:"expiresAt,omitempty"`
}

// FleetUser is what an operator sees of a User: their quota and use, and how
// many keys and computers they have, never the keys themselves.
type FleetUser struct {
	Name       string      `json:"name"`
	Quota      QuotaReport `json:"quota"`
	Keys       int         `json:"keys"`
	Computers  int         `json:"computers"`
	LastKeyUse *time.Time  `json:"lastKeyUse,omitempty"`
	Web        bool        `json:"web"`
}

// FleetWorkspaces views every workspace, sorted by owner and then name.
func (c Config) FleetWorkspaces(sandboxes []agentsv1beta1.Sandbox) []FleetWorkspace {
	views := make([]FleetWorkspace, 0, len(sandboxes))
	for i := range sandboxes {
		sb := &sandboxes[i]
		v := c.View(sb)
		views = append(views, FleetWorkspace{
			Name:                v.Name,
			Owner:               sb.Labels[workspace.OwnerLabel],
			State:               v.State,
			Image:               v.Image,
			Size:                v.Size,
			Limits:              v.Limits,
			Disk:                v.Disk,
			GPU:                 v.GPU,
			Docker:              v.Docker,
			Desktop:             v.Desktop,
			Requested:           v.Requested,
			RemoteControl:       v.RemoteControl,
			RemoteControlStatus: v.RemoteControlStatus,
			CreatedAt:           sb.CreationTimestamp.UTC(),
			ChangedAt:           lastTransition(sb),
			ExpiresAt:           v.ExpiresAt,
		})
	}
	slices.SortFunc(views, func(a, b FleetWorkspace) int {
		return strings.Compare(a.Owner+"/"+a.Name, b.Owner+"/"+b.Name)
	})
	return views
}

// FleetUsers views every User, with usage summed by Census, the sum Admit
// checks, sorted by name.
func (c Config) FleetUsers(users []*hatchv1alpha1.User, sandboxes []agentsv1beta1.Sandbox) []FleetUser {
	census := c.Census(users, sandboxes, nil)
	views := make([]FleetUser, 0, len(users))
	for i, u := range users {
		views = append(views, FleetUser{
			Name:       u.Name,
			Quota:      Report(u.Spec.Quota, census.Users[i].Used),
			Keys:       len(u.Spec.SSHKeys),
			Computers:  len(u.Spec.Computers),
			LastKeyUse: lastKeyUse(u.Status.KeysLastUsed),
			Web:        u.Spec.OIDC != nil,
		})
	}
	slices.SortFunc(views, func(a, b FleetUser) int { return strings.Compare(a.Name, b.Name) })
	return views
}

// lastTransition is when the workspace's conditions last changed: when it
// last started, became ready, was suspended or expired.
func lastTransition(sb *agentsv1beta1.Sandbox) *time.Time {
	times := make([]metav1.Time, 0, len(sb.Status.Conditions))
	for _, c := range sb.Status.Conditions {
		times = append(times, c.LastTransitionTime)
	}
	return latest(times)
}

func lastKeyUse(used map[string]metav1.Time) *time.Time {
	return latest(slices.Collect(maps.Values(used)))
}

// latest is the latest of times in UTC, or nil when none is set.
func latest(times []metav1.Time) *time.Time {
	var last time.Time
	for _, t := range times {
		if t.After(last) {
			last = t.Time
		}
	}
	if last.IsZero() {
		return nil
	}
	last = last.UTC()
	return &last
}
