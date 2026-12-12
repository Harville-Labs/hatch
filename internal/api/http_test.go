package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/prometheus/client_golang/prometheus"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/oidctest"
)

const (
	audience    = "hatch"
	mcpURL      = "https://hatch.example.com/mcp"
	metadataURL = "https://hatch.example.com/.well-known/oauth-protected-resource/mcp"
)

func withOIDC(u *unstructured.Unstructured, issuer, subject string) *unstructured.Unstructured {
	if err := unstructured.SetNestedStringMap(u.Object, map[string]string{"issuer": issuer, "subject": subject}, "spec", "oidc"); err != nil {
		panic(err)
	}
	return u
}

// httpHarness serves the API over HTTP with tokens from a test issuer that
// maps ada-sub to ada and bob-sub to bob.
type httpHarness struct {
	url     string
	issuer  *oidctest.Issuer
	metrics *prometheus.Registry
}

func newHTTPHarness(t *testing.T) *httpHarness {
	t.Helper()
	var issuer *oidctest.Issuer
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { issuer.Handler().ServeHTTP(w, r) }))
	t.Cleanup(idp.Close)
	issuer, err := oidctest.New(idp.URL)
	if err != nil {
		t.Fatal(err)
	}
	service, _, _ := newService(t,
		withOIDC(newUser("ada", 2, "4"), idp.URL, "ada-sub"),
		withOIDC(newUser("bob", 3, "8"), idp.URL, "bob-sub"),
		newUser("carol", 1, "1"))
	metrics := prometheus.NewRegistry()
	service.Metrics = api.NewMetrics(metrics)
	server := &api.HTTPServer{
		Resource: mcpURL,
		Issuer:   idp.URL,
		Verifier: &api.OIDCVerifier{Client: idp.Client(), Issuer: idp.URL, Audience: audience},
		Service:  service,
		Version:  "test",
		Log:      slog.New(slog.DiscardHandler),
	}
	handler, err := server.Handler()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &httpHarness{url: srv.URL, issuer: issuer, metrics: metrics}
}

func (h *httpHarness) token(t *testing.T, subject string) string {
	t.Helper()
	token, err := h.issuer.Mint(subject, audience, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return token
}

type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

func (h *httpHarness) connect(t *testing.T, token string) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	transport := &mcp.StreamableClientTransport{Endpoint: h.url + "/mcp", HTTPClient: &http.Client{Transport: bearer{token}}}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func TestHTTPActsAsTheUserTheTokenMapsTo(t *testing.T) {
	h := newHTTPHarness(t)
	ada := h.connect(t, h.token(t, "ada-sub"))
	created := mustCall(t, ada, "create_workspace", map[string]any{"name": "web", "image": "ghcr.io/harville-labs/hatch/workspace:latest"})
	if created["name"] != "web" {
		t.Fatalf("create_workspace = %v", created)
	}
	if list := mustCall(t, ada, "list_workspaces", nil); !strings.Contains(toJSON(t, list), `"name":"web"`) {
		t.Errorf("ada's list misses her workspace: %v", list)
	}

	bob := h.connect(t, h.token(t, "bob-sub"))
	if list := mustCall(t, bob, "list_workspaces", nil); strings.Contains(toJSON(t, list), `"name":"web"`) {
		t.Errorf("bob lists ada's workspace: %v", list)
	}
	if _, errText := call(t, bob, "delete_workspace", map[string]any{"name": "web", "confirm": "web"}); !strings.Contains(errText, "no workspace with that name") {
		t.Errorf("bob deleting ada's workspace gave %q; want not found", errText)
	}
	if list := mustCall(t, ada, "list_workspaces", nil); !strings.Contains(toJSON(t, list), `"name":"web"`) {
		t.Errorf("ada's workspace is gone after bob's delete: %v", list)
	}
}

func TestHTTPRefusesEveryBadTokenAlike(t *testing.T) {
	h := newHTTPHarness(t)
	mint := func(subject, aud string, expiry time.Time) string {
		token, err := h.issuer.Mint(subject, aud, expiry)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	stranger, err := oidctest.New(h.issuer.URL)
	if err != nil {
		t.Fatal(err)
	}
	forged, err := stranger.Mint("ada-sub", audience, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"no token":                        "",
		"a token that isn't a JWT":        "Bearer not-a-token",
		"an expired token":                "Bearer " + mint("ada-sub", audience, time.Now().Add(-time.Minute)),
		"a token for another audience":    "Bearer " + mint("ada-sub", "someone-else", time.Now().Add(time.Hour)),
		"a token signed by another key":   "Bearer " + forged,
		"a token for an unmapped subject": "Bearer " + mint("eve-sub", audience, time.Now().Add(time.Hour)),
		"a User without spec.oidc":        "Bearer " + mint("carol", audience, time.Now().Add(time.Hour)),
	}
	for name, header := range cases {
		req, _ := http.NewRequest(http.MethodPost, h.url+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: status %d, want 401", name, resp.StatusCode)
		}
		if challenge := resp.Header.Get("WWW-Authenticate"); !strings.Contains(challenge, `resource_metadata="`+metadataURL+`"`) {
			t.Errorf("%s: WWW-Authenticate %q doesn't point at %s", name, challenge, metadataURL)
		}
		if header != "" && strings.TrimSpace(string(body)) != "invalid token" {
			t.Errorf("%s: body %q; every refused token must read %q", name, body, "invalid token")
		}
	}
}

func TestHTTPServesProtectedResourceMetadata(t *testing.T) {
	h := newHTTPHarness(t)
	for _, path := range []string{"/.well-known/oauth-protected-resource/mcp", "/.well-known/oauth-protected-resource"} {
		resp, err := http.Get(h.url + path)
		if err != nil {
			t.Fatal(err)
		}
		var meta struct {
			Resource             string   `json:"resource"`
			AuthorizationServers []string `json:"authorization_servers"`
		}
		err = json.NewDecoder(resp.Body).Decode(&meta)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d, %v", path, resp.StatusCode, err)
		}
		if meta.Resource != mcpURL || len(meta.AuthorizationServers) != 1 || meta.AuthorizationServers[0] != h.issuer.URL {
			t.Errorf("%s: %+v; want resource %s and the issuer %s", path, meta, mcpURL, h.issuer.URL)
		}
	}
}

func TestHTTPRefusesABodyOverTheLimit(t *testing.T) {
	h := newHTTPHarness(t)
	huge := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"pad":"` + strings.Repeat("x", api.MaxRequestBody) + `"}}`
	req, _ := http.NewRequest(http.MethodPost, h.url+"/mcp", strings.NewReader(huge))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+h.token(t, "ada-sub"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode < 400 {
		t.Errorf("a %d-byte body got status %d; want it refused", len(huge), resp.StatusCode)
	}
}

func toJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
