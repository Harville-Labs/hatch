package api_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	goimage "image"
	"image/png"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/prometheus/client_golang/prometheus"
	"golang.org/x/crypto/ssh"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubefake "k8s.io/client-go/kubernetes/fake"
	"sigs.k8s.io/agent-sandbox/clients/k8s/clientset/versioned/fake"
	extensionsfake "sigs.k8s.io/agent-sandbox/clients/k8s/extensions/clientset/versioned/fake"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/sandbox"
)

const namespace = "hatch"

const settings = `
images:
  allowed: [ghcr.io/harville-labs/hatch/workspace]
  buildBase: ghcr.io/harville-labs/hatch/workspace
  buildRepository: registry.example.com/built
  pushSecret: hatch-push
builds: {wait: 200ms, insecureRegistry: false}
sizes:
  small: {cpu: "1", memory: 2Gi, requests: {cpu: 500m}}
  large: {cpu: "4", memory: 8Gi}
  gpu: {cpu: "1", memory: 2Gi, gpu: 1, runtimeClassName: nvidia}
defaultSize: small
disk: 10Gi
requestTTL: 1h
maxRequestTTL: 24h
gateway: {host: hatch.example.com, port: 22}
workspaceGateway: {host: hatch-gateway.hatch.svc.cluster.local, port: 22}
runtimeClassName: ""
gpu: {resource: nvidia.com/gpu, runtimeClassNames: [], runcRuntimeClassNames: [nvidia]}
`

func newSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

func newUser(name string, workspaces int32, cpu string) *unstructured.Unstructured {
	content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&hatchv1alpha1.User{
		TypeMeta:   metav1.TypeMeta{APIVersion: hatchv1alpha1.GroupVersion.String(), Kind: "User"},
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace, ResourceVersion: "1"},
		Spec: hatchv1alpha1.UserSpec{
			SSHKeys: []string{"ssh-ed25519 AAAA"},
			Quota: hatchv1alpha1.Quota{
				Workspaces: workspaces,
				CPU:        resource.MustParse(cpu),
				Memory:     resource.MustParse("32Gi"),
				Storage:    resource.MustParse("100Gi"),
			},
		},
	})
	if err != nil {
		panic(err)
	}
	return &unstructured.Unstructured{Object: content}
}

func withGPU(u *unstructured.Unstructured, gpu int64) *unstructured.Unstructured {
	if err := unstructured.SetNestedField(u.Object, gpu, "spec", "quota", "gpu"); err != nil {
		panic(err)
	}
	return u
}

// newService returns a Service on fake Kubernetes clients holding users.
func newService(t *testing.T, users ...runtime.Object) (*api.Service, *fake.Clientset, *kubefake.Clientset) {
	t.Helper()
	template, err := os.ReadFile("../../charts/hatch/files/workspace.yaml")
	if err != nil {
		t.Fatal(err)
	}
	build, err := os.ReadFile("../../charts/hatch/files/build.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := control.ParseConfig([]byte(settings), template, build)
	if err != nil {
		t.Fatal(err)
	}
	cs := fake.NewSimpleClientset()
	dynamic := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{hatchv1alpha1.UserResource: "UserList"}, users...)
	kube := kubefake.NewClientset()
	fleet := sandbox.NewFleet(cs, extensionsfake.NewSimpleClientset(), dynamic, kube, namespace)
	return &api.Service{Config: cfg, Fleet: fleet, Builds: sandbox.NewBuilds(kube, namespace), Now: time.Now, RestartTimeout: time.Second, GatewayHostKey: newSigner(t).PublicKey(),
		Metrics: api.NewMetrics(prometheus.NewRegistry())}, cs, kube
}

// harness runs the API's SSH server on a loopback port against fake
// Kubernetes clients, as the users ada and bob.
type harness struct {
	addr    string
	gateway ssh.Signer
	hostKey ssh.PublicKey
	sandbox *fake.Clientset
	kube    *kubefake.Clientset
	cfg     control.Config
	screens *fakeScreens
	service *api.Service
	metrics *prometheus.Registry
}

// fakeScreens answers every screenshot with a 1x1 PNG and records where it was asked.
type fakeScreens struct {
	mu    sync.Mutex
	asked []netip.AddrPort
}

var onePixelPNG = func() []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, goimage.NewRGBA(goimage.Rect(0, 0, 1, 1)))
	return b.Bytes()
}()

func (f *fakeScreens) Screenshot(_ context.Context, addr netip.AddrPort) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, addr)
	return onePixelPNG, nil
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	service, cs, kube := newService(t, newUser("ada", 2, "4"), withGPU(newUser("bob", 3, "8"), 1))
	screens := &fakeScreens{}
	service.Screens = screens
	metrics := prometheus.NewRegistry()
	service.Metrics = api.NewMetrics(metrics)
	gateway, host := newSigner(t), newSigner(t)
	server := &api.SSHServer{HostKey: host, Gateway: gateway.PublicKey(), Service: service, Version: "test", Log: slog.New(slog.DiscardHandler)}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = server.Serve(ctx, l) }()
	return &harness{addr: l.Addr().String(), gateway: gateway, hostKey: host.PublicKey(), sandbox: cs, kube: kube, cfg: service.Config, screens: screens, service: service, metrics: metrics}
}

func (h *harness) dial(t *testing.T, user string, key ssh.Signer) (*ssh.Client, error) {
	t.Helper()
	return ssh.Dial("tcp", h.addr, &ssh.ClientConfig{
		User:            user,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(key)},
		HostKeyCallback: ssh.FixedHostKey(h.hostKey),
		Timeout:         5 * time.Second,
	})
}

// connect opens an MCP session as user, the way `ssh -T` does: a session
// channel with a shell request and no terminal.
func (h *harness) connect(t *testing.T, user string) *mcp.ClientSession {
	t.Helper()
	client, err := h.dial(t, user, h.gateway)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	session, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Shell(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, &mcp.IOTransport{Reader: io.NopCloser(stdout), Writer: stdin}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// call runs a tool and returns its structured result, or its error text.
func call(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) (map[string]any, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	if res.IsError {
		var text []string
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				text = append(text, tc.Text)
			}
		}
		return nil, strings.Join(text, "\n")
	}
	var out map[string]any
	data, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out, ""
}

func mustCall(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) map[string]any {
	t.Helper()
	out, errText := call(t, cs, tool, args)
	if errText != "" {
		t.Fatalf("%s(%v) failed: %s", tool, args, errText)
	}
	return out
}
