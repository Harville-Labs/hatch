package api_test

import (
	"bytes"
	"context"
	goimage "image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	kubefake "k8s.io/client-go/kubernetes/fake"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned/fake"

	"github.com/Harville-Labs/hatch/internal/api"
)

// runPod starts the pod of the workspace name in the fake cluster, at ip.
func (h *harness) runPod(t *testing.T, name, ip string) {
	t.Helper()
	startPod(t, h.sandbox, h.kube, name, ip)
}

// startPod adds a running pod that the Sandbox name controls.
func startPod(t *testing.T, sandbox *fake.Clientset, kube *kubefake.Clientset, name, ip string) {
	t.Helper()
	ctx := context.Background()
	sandboxes := sandbox.AgentsV1beta1().Sandboxes(namespace)
	sb, err := sandboxes.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sb.UID = types.UID("uid-" + name)
	if _, err := sandboxes.Update(ctx, sb, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	controller := true
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace, OwnerReferences: []metav1.OwnerReference{
			{APIVersion: "agents.x-k8s.io/v1beta1", Kind: "Sandbox", Name: name, UID: sb.UID, Controller: &controller},
		}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, PodIP: ip},
	}
	if err := kube.Tracker().Add(pod); err != nil {
		t.Fatal(err)
	}
}

func TestScreenshotWorkspaceReturnsTheDesktopFromItsPod(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")
	created := mustCall(t, ada, "create_workspace", map[string]any{"name": "desk", "image": image, "desktop": true})
	if created["desktop"] != true {
		t.Fatalf("create_workspace reported %v, want desktop true", created["desktop"])
	}
	h.runPod(t, "desk", "10.0.0.7")

	res, err := ada.CallTool(context.Background(), &mcp.CallToolParams{Name: "screenshot_workspace", Arguments: map[string]any{"name": "desk"}})
	if err != nil || res.IsError {
		t.Fatalf("screenshot_workspace = %+v, %v", res, err)
	}
	img, ok := res.Content[0].(*mcp.ImageContent)
	if !ok || img.MIMEType != "image/png" || !bytes.Equal(img.Data, onePixelPNG) {
		t.Fatalf("content = %+v, want the desktop's PNG", res.Content)
	}
	if want := netip.MustParseAddrPort("10.0.0.7:8223"); len(h.screens.asked) != 1 || h.screens.asked[0] != want {
		t.Fatalf("asked %v, want only %s", h.screens.asked, want)
	}
}

func TestScreenshotWorkspaceExplainsWhyThereIsNoScreen(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")
	mustCall(t, ada, "create_workspace", map[string]any{"name": "plain", "image": image})
	mustCall(t, ada, "create_workspace", map[string]any{"name": "desk", "image": image, "desktop": true})
	if _, errText := call(t, ada, "screenshot_workspace", map[string]any{"name": "plain"}); !strings.Contains(errText, "has no desktop") {
		t.Errorf("a workspace without a desktop: %q", errText)
	}
	if _, errText := call(t, ada, "screenshot_workspace", map[string]any{"name": "desk"}); !strings.Contains(errText, "pod isn't running") {
		t.Errorf("a workspace with no running pod: %q", errText)
	}
	mustCall(t, ada, "sleep_workspace", map[string]any{"name": "desk"})
	if _, errText := call(t, ada, "screenshot_workspace", map[string]any{"name": "desk"}); !strings.Contains(errText, "isn't running") {
		t.Errorf("a suspended workspace: %q", errText)
	}
	if len(h.screens.asked) != 0 {
		t.Fatalf("asked a desktop %v", h.screens.asked)
	}
}

func TestHTTPScreensRefusesHostileAnswers(t *testing.T) {
	var big bytes.Buffer
	if err := png.Encode(&big, goimage.NewGray(goimage.Rect(0, 0, 4097, 1))); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"a redirect", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://169.254.169.254/", http.StatusFound)
		}},
		{"an error status", func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "no display", http.StatusServiceUnavailable)
		}},
		{"something other than a PNG", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) }},
		{"a PNG larger than any screen", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(big.Bytes()) }},
		{"a body over the limit", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(onePixelPNG)
			_, _ = w.Write(bytes.Repeat([]byte{0}, 17<<20))
		}},
		{"an answer slower than the timeout", func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(tt.handler)
			defer srv.Close()
			addr := netip.MustParseAddrPort(srv.Listener.Addr().String())
			if data, err := api.HTTPScreens(300*time.Millisecond).Screenshot(context.Background(), addr); err == nil {
				t.Fatalf("accepted %d bytes", len(data))
			}
		})
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/screenshot" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(onePixelPNG)
	}))
	defer srv.Close()
	data, err := api.HTTPScreens(time.Second).Screenshot(context.Background(), netip.MustParseAddrPort(srv.Listener.Addr().String()))
	if err != nil || !bytes.Equal(data, onePixelPNG) {
		t.Fatalf("a good screenshot: %d bytes, %v", len(data), err)
	}
}
