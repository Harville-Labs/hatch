package sandbox_test

import (
	"context"
	"errors"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const hostKeyLine = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIHpinnedhostkeypinnedhostkeypinnedhostkey"

func TestObserveReadsTheHostKeyPin(t *testing.T) {
	tests := []struct {
		name        string
		annotations map[string]string
		want        workspace.HostKeyPin
	}{
		{"no annotation", nil, workspace.HostKeyPin{}},
		{"pinned key", map[string]string{workspace.HostKeyAnnotation: hostKeyLine}, workspace.HostKeyPin{Pinned: true, Line: hostKeyLine}},
		{"empty annotation still counts as pinned", map[string]string{workspace.HostKeyAnnotation: ""}, workspace.HostKeyPin{Pinned: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sb := newSandbox(agentsv1beta1.SandboxOperatingModeRunning, nil)
			sb.Annotations = tt.annotations
			client, _ := newClient(sb)
			got, err := client.Observe(context.Background(), "dev")
			if err != nil {
				t.Fatal(err)
			}
			if got.HostKey != tt.want {
				t.Fatalf("HostKey = %+v, want %+v", got.HostKey, tt.want)
			}
		})
	}
}

func TestPinHostKeyRecordsTheKeyOnTheSandbox(t *testing.T) {
	client, cs := newClient(newSandbox(agentsv1beta1.SandboxOperatingModeRunning, nil))
	if err := client.PinHostKey(context.Background(), "dev", hostKeyLine); err != nil {
		t.Fatal(err)
	}
	sb, err := cs.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := sb.Annotations[workspace.HostKeyAnnotation]; got != hostKeyLine {
		t.Fatalf("annotation = %q, want %q", got, hostKeyLine)
	}
	if sb.Labels[workspace.Label] != "true" {
		t.Fatal("PinHostKey dropped the workspace label")
	}
}

func TestPinHostKeyNeverReplacesAPin(t *testing.T) {
	sb := newSandbox(agentsv1beta1.SandboxOperatingModeRunning, nil)
	sb.Annotations = map[string]string{workspace.HostKeyAnnotation: hostKeyLine}
	client, cs := newClient(sb)

	err := client.PinHostKey(context.Background(), "dev", "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIanotherkey")
	if !errors.Is(err, sandbox.ErrAlreadyPinned) {
		t.Fatalf("error = %v, want ErrAlreadyPinned", err)
	}
	got, err := cs.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Annotations[workspace.HostKeyAnnotation] != hostKeyLine {
		t.Fatalf("annotation = %q, want the original pin", got.Annotations[workspace.HostKeyAnnotation])
	}
}
