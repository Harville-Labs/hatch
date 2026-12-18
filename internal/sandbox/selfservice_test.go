package sandbox_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation/field"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubefake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned/fake"
	extensionsfake "sigs.k8s.io/agent-sandbox/clients/k8s/extensions/clientset/versioned/fake"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

// newSelfServiceFleet answers a failed JSON patch test as the API server does,
// with 422 Unprocessable Entity.
func newSelfServiceFleet(t *testing.T, secrets ...runtime.Object) (*sandbox.Fleet, *kubefake.Clientset) {
	t.Helper()
	user := newUser("ada", adaLine())
	user.SetResourceVersion("7")
	users := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{hatchv1alpha1.UserResource: "UserList"}, user)
	react := k8stesting.ObjectReaction(users.Tracker())
	users.PrependReactor("patch", "users", func(action k8stesting.Action) (bool, runtime.Object, error) {
		handled, obj, err := react(action)
		if _, ok := err.(apierrors.APIStatus); err != nil && !ok {
			err = apierrors.NewGenericServerResponse(http.StatusUnprocessableEntity, "", schema.GroupResource{}, "", err.Error(), 0, false)
		}
		return handled, obj, err
	})
	kube := kubefake.NewClientset(secrets...)
	return sandbox.NewFleet(fake.NewSimpleClientset(), extensionsfake.NewSimpleClientset(), users, kube, namespace), kube
}

func TestSetTemplatesChangesOnlyTheTemplatesOfAnUnchangedUser(t *testing.T) {
	fleet, _ := newSelfServiceFleet(t)
	ctx := context.Background()
	templates := []hatchv1alpha1.WorkspaceTemplate{{Name: "app", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Size: "large", Repo: "https://github.com/org/app.git"}}}
	if _, err := fleet.SetTemplates(ctx, "ada", "6", templates); !errors.Is(err, sandbox.ErrUserChanged) {
		t.Fatalf("a patch from an older read: %v; want ErrUserChanged", err)
	}
	user, err := fleet.SetTemplates(ctx, "ada", "7", templates)
	if err != nil {
		t.Fatal(err)
	}
	if len(user.Spec.Templates) != 1 || user.Spec.Templates[0].Repo != "https://github.com/org/app.git" || !slices.Equal(user.Spec.SSHKeys, []string{adaLine()}) {
		t.Errorf("after the patch: templates %+v, keys %q", user.Spec.Templates, user.Spec.SSHKeys)
	}
}

func TestSetSSHKeysChangesOnlyTheKeysOfAnUnchangedUser(t *testing.T) {
	fleet, _ := newSelfServiceFleet(t)
	ctx := context.Background()
	keys := []string{adaLine(), "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGlmLeoUQ2cKwpG4hPUHTGd8ue3JvzA1QuWJZIqP1Y0h desk"}

	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	laptop := workspace.Computer{Name: "laptop", Fingerprint: "SHA256:x", Origin: "claude-code 2.1", ConnectedAt: at, ExpiresAt: at.Add(workspace.ComputerTTL)}
	next := workspace.Keys{Lines: keys, Computers: []workspace.Computer{laptop}}

	if _, err := fleet.SetSSHKeys(ctx, "ada", "6", next); !errors.Is(err, sandbox.ErrUserChanged) {
		t.Fatalf("a patch from an older read: %v; want ErrUserChanged", err)
	}
	user, err := fleet.SetSSHKeys(ctx, "ada", "7", next)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(user.Spec.SSHKeys, keys) || user.Spec.Quota.Workspaces != 2 {
		t.Errorf("after the patch: keys %q, quota %+v; want the new keys and the quota untouched", user.Spec.SSHKeys, user.Spec.Quota)
	}
	if got := sandbox.KeysOf(user).Computers; len(got) != 1 || got[0].Name != laptop.Name || got[0].Origin != laptop.Origin || !got[0].ExpiresAt.Equal(laptop.ExpiresAt) {
		t.Errorf("computers after the patch = %+v; want %+v", got, laptop)
	}
}

func TestSetEnvCreatesTheOwnersSecretAndAnswersOnlyNames(t *testing.T) {
	fleet, kube := newSelfServiceFleet(t)
	ctx := context.Background()
	if names, err := fleet.EnvNames(ctx, "ada"); err != nil || len(names) != 0 {
		t.Fatalf("EnvNames without a Secret = %q, %v; want none", names, err)
	}
	if names, err := fleet.SetEnv(ctx, "ada", "GH_TOKEN", "ghp-1"); err != nil || !slices.Equal(names, []string{"GH_TOKEN"}) {
		t.Fatalf("SetEnv creating the Secret = %q, %v", names, err)
	}
	names, err := fleet.SetEnv(ctx, "ada", "ANTHROPIC_API_KEY", "sk-1")
	if err != nil || !slices.Equal(names, []string{"ANTHROPIC_API_KEY", "GH_TOKEN"}) {
		t.Fatalf("SetEnv on the existing Secret = %q, %v; want both names, sorted", names, err)
	}
	secret, err := kube.CoreV1().Secrets(namespace).Get(ctx, "hatch-env-ada", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if secret.Type != corev1.SecretTypeOpaque || secret.Labels[workspace.OwnerLabel] != "ada" || string(secret.Data["GH_TOKEN"]) != "ghp-1" || string(secret.Data["ANTHROPIC_API_KEY"]) != "sk-1" {
		t.Errorf("secret = type %s, labels %v, data %q; want Opaque, owner ada and both values", secret.Type, secret.Labels, secret.Data)
	}
	if names, err := fleet.UnsetEnv(ctx, "ada", "GH_TOKEN"); err != nil || !slices.Equal(names, []string{"ANTHROPIC_API_KEY"}) {
		t.Errorf("UnsetEnv = %q, %v; want only ANTHROPIC_API_KEY left", names, err)
	}
	if names, err := fleet.UnsetEnv(ctx, "bob", "GH_TOKEN"); err != nil || len(names) != 0 {
		t.Errorf("UnsetEnv without a Secret = %q, %v; want none and no error", names, err)
	}
}

func TestEnvNamesLabelsAnAdministratorsSecretWithItsOwner(t *testing.T) {
	made := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "hatch-env-ada", Namespace: namespace},
		Type:       corev1.SecretTypeOpaque,
		Data:       map[string][]byte{"OPENAI_API_KEY": []byte("sk-2")},
	}
	fleet, kube := newSelfServiceFleet(t, made)
	ctx := context.Background()
	if names, err := fleet.EnvNames(ctx, "ada"); err != nil || !slices.Equal(names, []string{"OPENAI_API_KEY"}) {
		t.Fatalf("EnvNames = %q, %v", names, err)
	}
	secret, err := kube.CoreV1().Secrets(namespace).Get(ctx, "hatch-env-ada", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if secret.Labels[workspace.OwnerLabel] != "ada" || string(secret.Data["OPENAI_API_KEY"]) != "sk-2" {
		t.Errorf("secret = labels %v, data %q; want the owner label added and the value kept", secret.Labels, secret.Data)
	}
}

func TestSetEnvNamesASecretTooLargeAsTheCallersToFix(t *testing.T) {
	fleet, kube := newSelfServiceFleet(t)
	tooLong := apierrors.NewInvalid(schema.GroupKind{Kind: "Secret"}, "hatch-env-ada",
		field.ErrorList{field.TooLong(field.NewPath("data"), "", 1<<20)})
	kube.PrependReactor("create", "secrets", func(k8stesting.Action) (bool, runtime.Object, error) { return true, nil, tooLong })
	_, err := fleet.SetEnv(context.Background(), "ada", "BIG", "x")
	var status apierrors.APIStatus
	if !errors.Is(err, sandbox.ErrEnvTooLarge) || errors.As(err, &status) {
		t.Errorf("SetEnv past the Secret size limit = %v; want ErrEnvTooLarge, not a Kubernetes error", err)
	}
}
