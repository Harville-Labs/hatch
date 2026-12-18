package control_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/idle"
)

func TestState(t *testing.T) {
	cond := func(typ agentsv1beta1.ConditionType, status metav1.ConditionStatus, reason string) metav1.Condition {
		return metav1.Condition{Type: string(typ), Status: status, Reason: reason}
	}
	ready := cond(agentsv1beta1.SandboxConditionReady, metav1.ConditionTrue, "DependenciesReady")
	tests := []struct {
		name       string
		mode       agentsv1beta1.SandboxOperatingMode
		conditions []metav1.Condition
		want       string
	}{
		{"ready", agentsv1beta1.SandboxOperatingModeRunning, []metav1.Condition{ready}, control.StateRunning},
		{"no status yet", agentsv1beta1.SandboxOperatingModeRunning, nil, control.StateStarting},
		{"not ready", agentsv1beta1.SandboxOperatingModeRunning, []metav1.Condition{cond(agentsv1beta1.SandboxConditionReady, metav1.ConditionFalse, "DependenciesNotReady")}, control.StateStarting},
		{"suspended", agentsv1beta1.SandboxOperatingModeSuspended, nil, control.StateSuspended},
		{"suspending while still ready", agentsv1beta1.SandboxOperatingModeSuspended, []metav1.Condition{ready}, control.StateSuspended},
		{"expired", agentsv1beta1.SandboxOperatingModeSuspended, []metav1.Condition{cond(agentsv1beta1.SandboxConditionReady, metav1.ConditionFalse, agentsv1beta1.SandboxReasonExpired)}, control.StateExpired},
	}
	for _, tt := range tests {
		sb := &agentsv1beta1.Sandbox{Spec: agentsv1beta1.SandboxSpec{OperatingMode: tt.mode}, Status: agentsv1beta1.SandboxStatus{Conditions: tt.conditions}}
		if got := control.State(sb); got != tt.want {
			t.Errorf("%s: State = %s, want %s", tt.name, got, tt.want)
		}
	}
}

func TestDetailGivesAnSSHConfigThatCanWakeTheWorkspace(t *testing.T) {
	c := newConfig(t)
	w := c.Detail(create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Size: "large", TTL: "1h"}}))
	for _, line := range []string{"Host dev\n", "HostName hatch.example.com\n", "Port 22\n", "User dev\n", "IdentitiesOnly yes\n", "IdentityFile ~/.ssh/id_ed25519\n"} {
		if !strings.Contains(w.SSHConfig, line) {
			t.Errorf("sshConfig lacks %q:\n%s", line, w.SSHConfig)
		}
	}
	if strings.Count(w.SSHConfig, "IdentityFile") != 1 {
		t.Errorf("sshConfig names more than one IdentityFile, so a client could offer several keys")
	}
	if w.Size != "large" || w.SSH != "ssh -p 22 dev@hatch.example.com" || w.ExpiresAt == nil || w.Requested {
		t.Errorf("Detail = %+v", w)
	}
	if c.View(create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}})).SSHConfig != "" {
		t.Error("View includes the sshConfig; only get_workspace should")
	}
}

func TestViewReportsTheWorkspacesRequestsLimitsAndDisk(t *testing.T) {
	c := newConfig(t)
	plain := c.View(create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Disk: "20Gi"}}))
	if plain.Size != "small" || plain.Requests != (control.Amounts{CPU: "500m", Memory: "2Gi"}) || plain.Limits != (control.Amounts{CPU: "1", Memory: "2Gi"}) || plain.Disk != "20Gi" {
		t.Errorf("View = size %s requests %+v limits %+v disk %s, want small's 500m/2Gi requested, 1/2Gi limits, 20Gi", plain.Size, plain.Requests, plain.Limits, plain.Disk)
	}
	docker := c.View(create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Docker: true}}))
	if docker.Requests != (control.Amounts{CPU: "750m", Memory: "2304Mi"}) || docker.Limits != (control.Amounts{CPU: "3", Memory: "6Gi"}) || docker.Disk != "30Gi" {
		t.Errorf("a Docker workspace's View = requests %+v limits %+v disk %s, want the daemon's counted too", docker.Requests, docker.Limits, docker.Disk)
	}
}

func TestSizeGuideListsEverySizesRequestsAndLimits(t *testing.T) {
	got := newConfig(t).SizeGuide()
	for _, want := range []string{
		"large requests 4 CPU and 8Gi memory, limited to 4 CPU and 8Gi memory",
		"medium requests 250m CPU and 512Mi memory, limited to 2 CPU and 4Gi memory",
		"small requests 500m CPU and 2Gi memory, limited to 1 CPU and 2Gi memory",
		"The default is small.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("SizeGuide() = %q, lacks %q", got, want)
		}
	}
}

func TestViewShowsTheRemoteControlStatusOfTheWorkspacesOwnHarnesses(t *testing.T) {
	c := newConfig(t)
	sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", RemoteControl: []string{"claude"}}})
	if got := c.View(sb).RemoteControlStatus; got != nil {
		t.Fatalf("RemoteControlStatus = %v before the idler recorded any", got)
	}
	sb.Annotations[idle.RemoteControlStatusAnnotation] = "claude=connected,codex=connected,bogus"
	if got := c.View(sb).RemoteControlStatus; !reflect.DeepEqual(got, map[string]string{"claude": "connected"}) {
		t.Fatalf("RemoteControlStatus = %v, want only claude's", got)
	}
}

func TestViewShowsWhatARunningWorkspaceIsInUseBy(t *testing.T) {
	c := newConfig(t)
	sb := create(t, c, control.CreateInput{Name: "dev", Image: "ghcr.io/harville-labs/hatch/workspace:latest"})
	sb.Annotations = map[string]string{idle.InUseAnnotation: "ssh,bogus,remote-control"}
	if got := c.View(sb).InUse; got != nil {
		t.Fatalf("InUse = %v while the workspace starts, want none", got)
	}
	sb.Status.Conditions = []metav1.Condition{{Type: string(agentsv1beta1.SandboxConditionReady), Status: metav1.ConditionTrue}}
	if got := c.View(sb).InUse; !reflect.DeepEqual(got, []idle.Use{idle.UseSSH, idle.UseRemoteControl}) {
		t.Fatalf("InUse = %v, want ssh and remote-control", got)
	}
	sb.Spec.OperatingMode = agentsv1beta1.SandboxOperatingModeSuspended
	if got := c.View(sb).InUse; got != nil {
		t.Fatalf("InUse = %v while the workspace sleeps, want none", got)
	}
}

func TestSinceIsWhenTheWorkspaceEnteredItsState(t *testing.T) {
	ranAt := metav1.NewTime(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
	sleptAt := metav1.NewTime(time.Date(2026, 12, 1, 17, 30, 0, 0, time.UTC))
	cond := func(typ agentsv1beta1.ConditionType, status metav1.ConditionStatus, reason string, at metav1.Time) metav1.Condition {
		return metav1.Condition{Type: string(typ), Status: status, Reason: reason, LastTransitionTime: at}
	}
	tests := []struct {
		name       string
		mode       agentsv1beta1.SandboxOperatingMode
		conditions []metav1.Condition
		want       *metav1.Time
	}{
		{"running since it became ready", agentsv1beta1.SandboxOperatingModeRunning, []metav1.Condition{
			cond(agentsv1beta1.SandboxConditionReady, metav1.ConditionTrue, agentsv1beta1.SandboxReasonDependenciesReady, ranAt),
		}, &ranAt},
		{"suspended since its pod was gone", agentsv1beta1.SandboxOperatingModeSuspended, []metav1.Condition{
			cond(agentsv1beta1.SandboxConditionReady, metav1.ConditionFalse, "SandboxSuspended", sleptAt),
			cond(agentsv1beta1.SandboxConditionSuspended, metav1.ConditionTrue, agentsv1beta1.SandboxReasonSuspendedPodTerminated, sleptAt),
		}, &sleptAt},
		{"suspending with its pod still terminating has no time yet", agentsv1beta1.SandboxOperatingModeSuspended, []metav1.Condition{
			cond(agentsv1beta1.SandboxConditionSuspended, metav1.ConditionFalse, agentsv1beta1.SandboxReasonSuspendedPodTerminating, ranAt),
		}, nil},
		{"starting has no time", agentsv1beta1.SandboxOperatingModeRunning, []metav1.Condition{
			cond(agentsv1beta1.SandboxConditionReady, metav1.ConditionFalse, agentsv1beta1.SandboxReasonDependenciesNotReady, sleptAt),
		}, nil},
		{"expired since its ttl ended", agentsv1beta1.SandboxOperatingModeSuspended, []metav1.Condition{
			cond(agentsv1beta1.SandboxConditionReady, metav1.ConditionFalse, agentsv1beta1.SandboxReasonExpired, sleptAt),
		}, &sleptAt},
		{"no status yet", agentsv1beta1.SandboxOperatingModeRunning, nil, nil},
	}
	c := newConfig(t)
	for _, tt := range tests {
		sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}})
		sb.Spec.OperatingMode = tt.mode
		sb.Status.Conditions = tt.conditions
		got := c.View(sb).Since
		switch {
		case tt.want == nil && got != nil:
			t.Errorf("%s: since = %s, want none", tt.name, got)
		case tt.want != nil && (got == nil || !got.Equal(tt.want.Time)):
			t.Errorf("%s: since = %v, want %s", tt.name, got, tt.want.Time)
		}
	}
}
