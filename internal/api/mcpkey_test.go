package api_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func TestCreateMintsAKeyOnlyTheNewWorkspaceMounts(t *testing.T) {
	h := newHarness(t)
	mustCall(t, h.connect(t, "ada"), "create_workspace", map[string]any{"name": "dev", "image": image})

	ctx := context.Background()
	sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(ctx, "dev", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	secret, err := h.kube.CoreV1().Secrets(namespace).Get(ctx, "hatch-mcp-dev", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("create_workspace made no MCP key Secret: %v", err)
	}
	signer, err := ssh.ParsePrivateKey(secret.Data["id_ed25519"])
	if err != nil {
		t.Fatal(err)
	}
	if sb.Annotations[workspace.MCPKeyAnnotation] != workspace.HostKeyLine(signer.PublicKey()) {
		t.Fatalf("the Sandbox's %s %q is not the Secret's key", workspace.MCPKeyAnnotation, sb.Annotations[workspace.MCPKeyAnnotation])
	}
	if refs := secret.OwnerReferences; len(refs) != 1 || refs[0].Name != "dev" || refs[0].UID != sb.UID {
		t.Fatalf("Secret owner references = %+v, want the dev Sandbox", refs)
	}
	if secret.Type != control.MCPSecretType {
		t.Fatalf("Secret type = %s", secret.Type)
	}
}

func TestAWorkspaceKeyActsAsItsOwnerButCantDeleteItsOwnWorkspace(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")
	for _, name := range []string{"dev", "child"} {
		mustCall(t, ada, "create_workspace", map[string]any{"name": name, "image": image})
	}
	mustCall(t, h.connect(t, "bob"), "create_workspace", map[string]any{"name": "theirs", "image": image})

	fromDev := h.connect(t, "ada/dev")
	list := mustCall(t, fromDev, "list_workspaces", nil)
	var names []string
	for _, w := range list["workspaces"].([]any) {
		names = append(names, w.(map[string]any)["name"].(string))
	}
	if strings.Join(names, ",") != "child,dev" {
		t.Fatalf("list_workspaces from dev = %v, want ada's child and dev and not bob's", names)
	}
	if _, errText := call(t, fromDev, "delete_workspace", map[string]any{"name": "dev", "confirm": "dev"}); !strings.Contains(errText, "can't delete itself") {
		t.Fatalf("dev deleting itself: %q", errText)
	}
	if _, errText := call(t, fromDev, "delete_workspace", map[string]any{"name": "theirs", "confirm": "theirs"}); !strings.Contains(errText, "no workspace with that name") {
		t.Fatalf("dev deleting bob's workspace: %q", errText)
	}
	mustCall(t, fromDev, "delete_workspace", map[string]any{"name": "child", "confirm": "child"})
}

func TestCreateDeletesTheWorkspaceWhenItsKeyCantBeStored(t *testing.T) {
	h := newHarness(t)
	h.kube.PrependReactor("create", "secrets", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("admission refused it")
	})
	_, errText := call(t, h.connect(t, "ada"), "create_workspace", map[string]any{"name": "dev", "image": image})
	if !strings.Contains(errText, "admission refused it") {
		t.Fatalf("create_workspace error = %q, want the Secret's error", errText)
	}
	if _, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{}); err == nil {
		t.Fatal("the Sandbox is left without its key, so its pod would never start")
	}
}
