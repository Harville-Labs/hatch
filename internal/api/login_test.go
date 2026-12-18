package api_test

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
)

func enableLogins(h *harness) {
	h.service.Config.Logins = control.Logins{Enabled: true, StorageClassName: "rwx", Size: resource.MustParse("64Mi")}
}

func claimCreates(h *harness) int {
	n := 0
	for _, a := range h.kube.Actions() {
		if a.GetVerb() == "create" && a.GetResource().Resource == "persistentvolumeclaims" {
			n++
		}
	}
	return n
}

func loginClaims(t *testing.T, h *harness) []corev1.PersistentVolumeClaim {
	t.Helper()
	list, err := h.kube.CoreV1().PersistentVolumeClaims(namespace).List(context.Background(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return list.Items
}

func TestCreateMakesTheCallersLoginClaimOnce(t *testing.T) {
	h := newHarness(t)
	enableLogins(h)
	ada := h.connect(t, "ada")

	mustCall(t, ada, "create_workspace", map[string]any{"name": "one", "image": image})
	mustCall(t, ada, "create_workspace", map[string]any{"name": "two", "image": image})
	claims := loginClaims(t, h)
	if len(claims) != 1 || claims[0].Name != "hatch-login-ada" || claimCreates(h) != 1 {
		t.Fatalf("claims %v after %d creates, want hatch-login-ada made once", claims, claimCreates(h))
	}
	if refs := claims[0].OwnerReferences; len(refs) != 1 || refs[0].Kind != "User" || refs[0].Name != "ada" {
		t.Fatalf("owner references = %+v, want User ada", refs)
	}
}

func TestCreateKeepsAnExistingLoginClaim(t *testing.T) {
	h := newHarness(t)
	enableLogins(h)
	existing := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: "hatch-login-ada", Namespace: namespace, Labels: map[string]string{"kept": "true"}}}
	if _, err := h.kube.CoreV1().PersistentVolumeClaims(namespace).Create(context.Background(), existing, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	ada := h.connect(t, "ada")

	mustCall(t, ada, "create_workspace", map[string]any{"name": "dev", "image": image})
	if claims := loginClaims(t, h); len(claims) != 1 || claims[0].Labels["kept"] != "true" || claimCreates(h) != 1 {
		t.Fatalf("claims = %v after %d creates, want the existing claim untouched", claims, claimCreates(h))
	}
}

func TestWithoutLoginsNoClaimIsMade(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")

	mustCall(t, ada, "create_workspace", map[string]any{"name": "dev", "image": image})
	mustCall(t, ada, "update_workspace", map[string]any{"name": "dev", "ttl": "2h"})
	if claims := loginClaims(t, h); len(claims) != 0 {
		t.Fatalf("claims = %v, want none while logins are disabled", claims)
	}
}

func TestUpdateGivesAnExistingWorkspaceTheSharedLogin(t *testing.T) {
	h := newHarness(t)
	if _, err := h.service.Create(context.Background(), "ada", control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: image}}); err != nil {
		t.Fatal(err)
	}
	enableLogins(h)
	ada := h.connect(t, "ada")

	mustCall(t, ada, "update_workspace", map[string]any{"name": "dev", "ttl": "2h"})
	if claims := loginClaims(t, h); len(claims) != 1 || claims[0].Name != "hatch-login-ada" {
		t.Fatalf("claims = %v, want hatch-login-ada", claims)
	}
	sb, err := h.sandbox.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), "dev", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if init := sb.Spec.PodTemplate.Spec.InitContainers; len(init) != 1 || init[0].Name != control.LoginContainer {
		t.Fatalf("init containers = %v, want the login init container", init)
	}
}
