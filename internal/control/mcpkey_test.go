package control_test

import (
	"bytes"
	"crypto/rand"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"k8s.io/apimachinery/pkg/types"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func TestAWorkspaceMountsOnlyItsOwnMCPKey(t *testing.T) {
	c := newConfig(t)
	key, err := control.NewMCPKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sb := control.WithMCPKey(create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", Docker: true}}), key.Public)

	if sb.Annotations[workspace.MCPKeyAnnotation] != workspace.HostKeyLine(key.Public) {
		t.Fatalf("annotation = %q, want the key's public half", sb.Annotations[workspace.MCPKeyAnnotation])
	}
	var secrets []string
	for _, v := range sb.Spec.PodTemplate.Spec.Volumes {
		if v.Secret != nil && strings.HasPrefix(v.Secret.SecretName, control.MCPSecretPrefix) {
			secrets = append(secrets, v.Secret.SecretName)
		}
	}
	if len(secrets) != 1 || secrets[0] != "hatch-mcp-dev" {
		t.Fatalf("dev mounts MCP key Secrets %v, want only hatch-mcp-dev", secrets)
	}
	for _, ct := range sb.Spec.PodTemplate.Spec.Containers {
		mounted := false
		for _, m := range ct.VolumeMounts {
			if m.Name == control.MCPVolume {
				mounted = m.MountPath == control.MCPDir && m.ReadOnly
			}
		}
		if mounted != (ct.Name == control.Container) {
			t.Fatalf("container %s mounts the MCP key: %v; only the workspace container may, read-only at %s", ct.Name, mounted, control.MCPDir)
		}
	}
}

func TestTheMCPKeySecretSignsAsTheAnnotatedKeyAndPinsTheGateway(t *testing.T) {
	c := newConfig(t)
	key, err := control.NewMCPKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	gateway := newPublicKey(t)
	sb := control.WithMCPKey(create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest"}}), key.Public)
	sb.UID = types.UID("uid-1")
	secret := c.MCPKeySecret(sb, key, gateway)

	if secret.Name != "hatch-mcp-dev" || secret.Type != control.MCPSecretType {
		t.Fatalf("secret %s of type %s, want hatch-mcp-dev of type %s", secret.Name, secret.Type, control.MCPSecretType)
	}
	if refs := secret.OwnerReferences; len(refs) != 1 || refs[0].Kind != "Sandbox" || refs[0].Name != "dev" || refs[0].UID != "uid-1" {
		t.Fatalf("owner references = %+v, want the Sandbox, so deleting it deletes the key", refs)
	}
	signer, err := ssh.ParsePrivateKey(secret.Data["id_ed25519"])
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(signer.PublicKey().Marshal(), key.Public.Marshal()) {
		t.Fatal("the private key in the Secret is not the annotated key's")
	}
	if got := string(secret.Data["known_hosts"]); got != "hatch-mcp "+workspace.HostKeyLine(gateway)+"\n" {
		t.Fatalf("known_hosts = %q, want the gateway's host key under the alias hatch-mcp", got)
	}
	conf := string(secret.Data["ssh.conf"])
	for _, want := range []string{"Host hatch-mcp\n", "HostName hatch-gateway.hatch.svc.cluster.local\n", "User hatch\n",
		"IdentityFile /etc/hatch/mcp/id_ed25519\n", "HostKeyAlias hatch-mcp\n", "StrictHostKeyChecking yes\n"} {
		if !strings.Contains(conf, want) {
			t.Fatalf("ssh.conf lacks %q:\n%s", want, conf)
		}
	}
}

func newPublicKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	key, err := control.NewMCPKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key.Public
}
