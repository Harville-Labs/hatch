package control

import (
	"crypto/ed25519"
	"encoding/pem"
	"fmt"
	"io"
	"strings"

	"golang.org/x/crypto/ssh"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

// A workspace the API creates gets its own key to the hatch MCP server: a
// Secret it alone mounts at MCPDir, holding the private key, the gateway's
// pinned host key and an ssh config entry for MCPHost. The Sandbox's
// MCPKeyAnnotation holds the public key the gateway accepts.
const (
	MCPVolume       = "mcp"
	MCPDir          = "/etc/hatch/mcp"
	MCPSecretPrefix = "hatch-mcp-"
	MCPHost         = "hatch-mcp"

	MCPSecretType corev1.SecretType = "hatch.harville.dev/mcp-key"
)

func MCPSecret(name workspace.Name) string {
	return MCPSecretPrefix + string(name)
}

type MCPKey struct {
	Private []byte
	Public  ssh.PublicKey
}

// NewMCPKey makes an ed25519 key pair from random.
func NewMCPKey(random io.Reader) (MCPKey, error) {
	pub, priv, err := ed25519.GenerateKey(random)
	if err != nil {
		return MCPKey{}, fmt.Errorf("generate workspace MCP key: %w", err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "hatch-mcp")
	if err != nil {
		return MCPKey{}, err
	}
	public, err := ssh.NewPublicKey(pub)
	if err != nil {
		return MCPKey{}, err
	}
	return MCPKey{Private: pem.EncodeToMemory(block), Public: public}, nil
}

// WithMCPKey returns sb with public as its MCP key and the key's Secret
// mounted read-only in the workspace container.
func WithMCPKey(sb *agentsv1beta1.Sandbox, public ssh.PublicKey) *agentsv1beta1.Sandbox {
	sb = sb.DeepCopy()
	if sb.Annotations == nil {
		sb.Annotations = map[string]string{}
	}
	sb.Annotations[workspace.MCPKeyAnnotation] = workspace.HostKeyLine(public)
	pod := &sb.Spec.PodTemplate.Spec
	mode := int32(0o440)
	pod.Volumes = append(pod.Volumes, corev1.Volume{Name: MCPVolume, VolumeSource: corev1.VolumeSource{
		Secret: &corev1.SecretVolumeSource{SecretName: MCPSecret(workspace.Name(sb.Name)), DefaultMode: &mode},
	}})
	for i := range pod.Containers {
		if pod.Containers[i].Name == Container {
			pod.Containers[i].VolumeMounts = append(pod.Containers[i].VolumeMounts,
				corev1.VolumeMount{Name: MCPVolume, MountPath: MCPDir, ReadOnly: true})
		}
	}
	return sb
}

// MCPKeySecret is the Secret holding key for the workspace sb, deleted with
// it. gatewayHostKey is the host key the workspace's ssh client pins.
func (c Config) MCPKeySecret(sb *agentsv1beta1.Sandbox, key MCPKey, gatewayHostKey ssh.PublicKey) *corev1.Secret {
	config := strings.Join([]string{
		"Host " + MCPHost,
		"  HostName " + c.WorkspaceGateway.Host,
		fmt.Sprintf("  Port %d", c.WorkspaceGateway.Port),
		"  User " + string(workspace.Reserved),
		"  IdentityFile " + MCPDir + "/id_ed25519",
		"  IdentitiesOnly yes",
		"  HostKeyAlias " + MCPHost,
		"  UserKnownHostsFile " + MCPDir + "/known_hosts",
		"  StrictHostKeyChecking yes",
		"  RequestTTY no",
		"  BatchMode yes",
		"",
	}, "\n")
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:   MCPSecret(workspace.Name(sb.Name)),
			Labels: map[string]string{workspace.OwnerLabel: sb.Labels[workspace.OwnerLabel]},
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: agentsv1beta1.GroupVersion.String(), Kind: "Sandbox", Name: sb.Name, UID: sb.UID,
			}},
		},
		Type: MCPSecretType,
		Data: map[string][]byte{
			"id_ed25519":  key.Private,
			"known_hosts": []byte(MCPHost + " " + workspace.HostKeyLine(gatewayHostKey) + "\n"),
			"ssh.conf":    []byte(config),
		},
	}
}
