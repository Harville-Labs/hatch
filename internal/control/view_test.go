package control_test

import (
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/control"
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
	w := c.Detail(create(t, c, control.CreateInput{Name: "dev", Image: "ghcr.io/harville-labs/hatch/workspace:main", Size: "large", TTL: "1h"}))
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
	if c.View(create(t, c, control.CreateInput{Name: "dev", Image: "ghcr.io/harville-labs/hatch/workspace:main"})).SSHConfig != "" {
		t.Error("View includes the sshConfig; only get_workspace should")
	}
}
