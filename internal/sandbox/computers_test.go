package sandbox_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned/fake"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func computerKey(t *testing.T) (ssh.PublicKey, string) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return key, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}

func TestAnExpiredComputersKeyOpensNoWorkspace(t *testing.T) {
	expired, expiredLine := computerKey(t)
	live, liveLine := computerKey(t)
	now := time.Now()
	user := newUser("ada", expiredLine, liveLine)
	computers := []any{}
	for name, c := range map[string]struct {
		key     ssh.PublicKey
		expires time.Time
	}{"old": {expired, now.Add(-time.Minute)}, "laptop": {live, now.Add(time.Hour)}} {
		content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&hatchv1alpha1.Computer{
			Name: name, Fingerprint: ssh.FingerprintSHA256(c.key), Origin: "test",
			ConnectedAt: metav1.NewTime(now.Add(-time.Hour)), ExpiresAt: metav1.NewTime(c.expires),
		})
		if err != nil {
			t.Fatal(err)
		}
		computers = append(computers, content)
	}
	if err := unstructured.SetNestedSlice(user.Object, computers, "spec", "computers"); err != nil {
		t.Fatal(err)
	}
	cs := fake.NewSimpleClientset()
	if err := cs.Tracker().Create(agentsv1beta1.GroupVersion.WithResource("sandboxes"), newSandbox(agentsv1beta1.SandboxOperatingModeRunning, nil), namespace); err != nil {
		t.Fatal(err)
	}
	users := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{hatchv1alpha1.UserResource: "UserList"}, user)
	got, err := sandbox.New(cs, users, namespace).Observe(context.Background(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Owner.Keys) != 1 || ssh.FingerprintSHA256(got.Owner.Keys[0]) != ssh.FingerprintSHA256(live) {
		t.Fatalf("the gateway would accept %d keys; want only the laptop's, which hasn't expired", len(got.Owner.Keys))
	}
	if _, err := workspace.KeyCaller([]workspace.Owner{got.Owner}, nil, expired); err == nil {
		t.Error("the expired key reaches the hatch API")
	}
}
