package control_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func TestFleetUsersCountsUsageAsAdmitDoesAndShowsNoKey(t *testing.T) {
	c := newConfig(t)
	large := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Size: "large"}})
	older, newer := metav1.NewTime(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), metav1.NewTime(time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))
	ada := censusUser("ada", 2)
	ada.Spec.SSHKeys = []string{"ssh-ed25519 AAAAsecretkey ada@laptop", "ssh-ed25519 AAAAother ada@phone"}
	ada.Spec.Computers = []hatchv1alpha1.Computer{{Name: "laptop", Fingerprint: "SHA256:fingerprint", Origin: "claude"}}
	ada.Spec.OIDC = &hatchv1alpha1.OIDCIdentity{Issuer: "https://id.example.com", Subject: "ada-subject"}
	ada.Status.KeysLastUsed = map[string]metav1.Time{"SHA256:a": older, "SHA256:b": newer}

	users := c.FleetUsers([]*hatchv1alpha1.User{censusUser("bob", 1), ada}, []agentsv1beta1.Sandbox{*large})

	if len(users) != 2 || users[0].Name != "ada" || users[1].Name != "bob" {
		t.Fatalf("users = %+v, want ada then bob", users)
	}
	got := users[0]
	admitted := control.UsageOf([]control.Resources{c.ResourcesOf(large.Spec.SandboxBlueprint)})
	if want := control.Report(ada.Spec.Quota, admitted); !reflect.DeepEqual(got.Quota, want) {
		t.Errorf("ada's quota = %+v, want what UsageOf counts: %+v", got.Quota, want)
	}
	if got.Keys != 2 || got.Computers != 1 || !got.Web || got.LastKeyUse == nil || !got.LastKeyUse.Equal(newer.Time) {
		t.Errorf("ada = %+v, want 2 keys, 1 computer, web sign-in and her latest key use %s", got, newer)
	}
	data, err := json.Marshal(users)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"AAAA", "SHA256:", "laptop", "ada-subject", "id.example.com"} {
		if strings.Contains(string(data), secret) {
			t.Errorf("the User view holds %q: %s", secret, data)
		}
	}
}

func TestFleetWorkspacesShowsEveryOwnersWorkspaceWithoutItsKeys(t *testing.T) {
	c := newConfig(t)
	dev := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}})
	stray := create(t, c, control.CreateInput{Name: "box", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}})
	stray.Labels[workspace.OwnerLabel] = "bob"
	stray.Spec.OperatingMode = agentsv1beta1.SandboxOperatingModeSuspended
	changed := metav1.NewTime(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC))
	stray.Status.Conditions = []metav1.Condition{{Type: "Ready", LastTransitionTime: metav1.NewTime(changed.Add(-time.Hour))}, {Type: "Suspended", LastTransitionTime: changed}}
	stray.Annotations = map[string]string{workspace.MCPKeyAnnotation: "ssh-ed25519 AAAAmcpkey", workspace.HostKeyAnnotation: "ssh-ed25519 AAAAhostkey"}

	views := c.FleetWorkspaces([]agentsv1beta1.Sandbox{*stray, *dev})

	if len(views) != 2 || views[0].Owner != "ada" || views[0].Name != "dev" || views[1].Owner != "bob" || views[1].State != "suspended" {
		t.Fatalf("views = %+v, want ada's dev, then bob's suspended box", views)
	}
	if views[1].ChangedAt == nil || !views[1].ChangedAt.Equal(changed.Time) {
		t.Errorf("box changedAt = %v, want its latest condition change %s", views[1].ChangedAt, changed)
	}
	data, err := json.Marshal(views)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"AAAA", "sshConfig", `"ssh"`, "HATCH_"} {
		if strings.Contains(string(data), secret) {
			t.Errorf("the workspace view holds %q: %s", secret, data)
		}
	}
}
