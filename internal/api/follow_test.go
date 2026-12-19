package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned/fake"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
)

const oldRelease = "ghcr.io/harville-labs/hatch/workspace:v0.1.4"

func containerImage(t *testing.T, cs *fake.Clientset, name string) string {
	t.Helper()
	sb, err := cs.AgentsV1beta1().Sandboxes(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, ct := range sb.Spec.PodTemplate.Spec.Containers {
		if ct.Name == control.Container {
			return ct.Image
		}
	}
	t.Fatal("no workspace container")
	return ""
}

func setImage(t *testing.T, cs *fake.Clientset, name, image string) {
	t.Helper()
	sandboxes := cs.AgentsV1beta1().Sandboxes(namespace)
	sb, err := sandboxes.Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sb.Spec.PodTemplate.Spec.Containers[0].Image = image
	if _, err := sandboxes.Update(context.Background(), sb, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestFollowDefaultsMovesOnlyFollowingWorkspacesToTheDefaultImage(t *testing.T) {
	svc, cs, _ := newService(t, newUser("ada", 3, "8"))
	ctx := context.Background()
	for _, in := range []control.CreateInput{
		{Name: "following"},
		{Name: "pinned", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: oldRelease}},
	} {
		if _, err := svc.Create(ctx, "ada", in); err != nil {
			t.Fatal(err)
		}
	}
	setImage(t, cs, "following", oldRelease)

	if err := svc.FollowDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	if got := containerImage(t, cs, "following"); got != image {
		t.Errorf("following workspace runs %s, want the default %s", got, image)
	}
	if got := containerImage(t, cs, "pinned"); got != oldRelease {
		t.Errorf("pinned workspace runs %s, want %s kept", got, oldRelease)
	}
	sb, err := cs.AgentsV1beta1().Sandboxes(namespace).Get(ctx, "following", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if sb.Spec.OperatingMode != agentsv1beta1.SandboxOperatingModeRunning {
		t.Errorf("FollowDefaults set the workspace %s; it must leave the pod to the idler", sb.Spec.OperatingMode)
	}
}

func TestWebUpdateChoosesBetweenTheDefaultAndAPinnedImage(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	if status, body, _ := ada.do(http.MethodPost, "/api/workspaces", `{"name":"web"}`); status != http.StatusCreated || !strings.Contains(body, `"followsDefault":true`) {
		t.Fatalf("create without an image: %d %s; want it to follow the default", status, body)
	}
	ada.do(http.MethodPost, "/api/workspaces/web/sleep", "")
	steps := []struct{ body, want string }{
		{`{"image":"` + oldRelease + `"}`, `"followsDefault":false`},
		{`{"image":"default"}`, `"followsDefault":true`},
	}
	for _, s := range steps {
		if status, body, _ := ada.do(http.MethodPatch, "/api/workspaces/web", s.body); status != http.StatusOK || !strings.Contains(body, s.want) {
			t.Errorf("PATCH %s: %d %s; want 200 with %s", s.body, status, body, s.want)
		}
	}
	if _, body, _ := ada.do(http.MethodGet, "/api/workspaces/web", ""); !strings.Contains(body, `"image":"`+image+`"`) {
		t.Errorf("after default the workspace shows %s; want the default image %s", body, image)
	}
}
