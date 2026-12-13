package sandbox_test

import (
	"context"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned/fake"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func TestRecordUseWritesTheStatusAtMostHourlyAndForgetsRemovedKeys(t *testing.T) {
	ada := newUser("ada", adaLine())
	if err := unstructured.SetNestedField(ada.Object, map[string]any{"SHA256:gone": "2026-01-01T00:00:00Z"}, "status", "keysLastUsed"); err != nil {
		t.Fatal(err)
	}
	users := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{hatchv1alpha1.UserResource: "UserList"}, ada)
	c := sandbox.New(fake.NewSimpleClientset(), users, namespace)
	ctx := context.Background()
	fp := workspace.DescribeKeys([]string{adaLine()})[0].Fingerprint
	start := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

	lastUsed := func() map[string]metav1.Time {
		t.Helper()
		u, err := c.User(ctx, "ada")
		if err != nil {
			t.Fatal(err)
		}
		if len(u.Spec.SSHKeys) != 1 {
			t.Fatalf("sshKeys = %v; recording a login changed the spec", u.Spec.SSHKeys)
		}
		return u.Status.KeysLastUsed
	}
	writes := func() int {
		n := 0
		for _, a := range users.Actions() {
			if a.GetVerb() == "patch" && a.GetSubresource() == "status" {
				n++
			}
		}
		return n
	}

	if err := c.RecordUse(ctx, "ada", fp, start); err != nil {
		t.Fatal(err)
	}
	got := lastUsed()
	if !got[fp].Time.Equal(start) {
		t.Fatalf("keysLastUsed = %v, want %s at %s", got, fp, start)
	}
	if _, ok := got["SHA256:gone"]; ok {
		t.Fatalf("keysLastUsed = %v, still holds a key ada no longer has", got)
	}
	if err := c.RecordUse(ctx, "ada", fp, start.Add(59*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if writes() != 1 || !lastUsed()[fp].Time.Equal(start) {
		t.Fatalf("a login 59 minutes later wrote the status: %d writes, keysLastUsed %v", writes(), lastUsed())
	}
	if err := c.RecordUse(ctx, "ada", fp, start.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if writes() != 2 || !lastUsed()[fp].Time.Equal(start.Add(time.Hour)) {
		t.Fatalf("a login an hour later: %d writes, keysLastUsed %v; want it recorded", writes(), lastUsed())
	}
}
