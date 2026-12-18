package login_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/login"
)

func modelServer(t *testing.T, key string, handler http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if key != "" && r.Header.Get("Authorization") != "Bearer "+key {
			http.Error(w, `{"error":"bad key"}`, http.StatusUnauthorized)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1"
}

func listing(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprint(w, body)
	}
}

func TestAProbeListsTheServersModelsSortedOnceEach(t *testing.T) {
	base := modelServer(t, "", listing(`{"object":"list","data":[{"id":"qwen3"},{"id":"llama3.1:8b"},{"id":"qwen3"},{"id":"bad id"}]}`))
	p := login.ProbeModels(context.Background(), login.ProbeClient, base+"/", "")
	if p.State != login.Reachable || strings.Join(p.Models, ",") != "llama3.1:8b,qwen3" || p.Message != "" {
		t.Fatalf("probe = %+v, want reachable with llama3.1:8b and qwen3", p)
	}
}

func TestAProbeSendsTheKeyAndSaysWhenTheServerRefusesIt(t *testing.T) {
	base := modelServer(t, "sekret", listing(`{"data":[{"id":"m"}]}`))
	if p := login.ProbeModels(context.Background(), login.ProbeClient, base, "sekret"); p.State != login.Reachable || len(p.Models) != 1 {
		t.Fatalf("with the key: %+v, want reachable", p)
	}
	if p := login.ProbeModels(context.Background(), login.ProbeClient, base, "wrong"); p.State != login.KeyRefused || !strings.Contains(p.Message, "refused the API key") {
		t.Fatalf("with a wrong key: %+v, want refused", p)
	}
	if p := login.ProbeModels(context.Background(), login.ProbeClient, base, ""); p.State != login.KeyRefused || !strings.Contains(p.Message, "wants an API key") {
		t.Fatalf("without a key: %+v, want refused", p)
	}
}

func TestAProbeExplainsAnAnswerThatIsntAModelList(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"a wrong path":        listing(`{"data":[]}`),
		"an HTML page":        func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, "<html>hi</html>") },
		"JSON without models": func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, `{"ok":true}`) },
		"a server-side error": func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "boom", http.StatusBadGateway) },
		"a sign-in redirect":  func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/login", http.StatusFound) },
	}
	for name, handler := range cases {
		base := modelServer(t, "", handler)
		if name == "a wrong path" {
			base = strings.TrimSuffix(base, "/v1")
		}
		if p := login.ProbeModels(context.Background(), login.ProbeClient, base, ""); p.State != login.NotOpenAI || !strings.Contains(p.Message, "/v1") || strings.Contains(p.Message, "redirects") {
			t.Errorf("%s: %+v, want invalid with a hint about /v1", name, p)
		}
	}
}

func TestAProbeOfAServerWithNoModelsSaysToLoadOne(t *testing.T) {
	base := modelServer(t, "", listing(`{"data":[]}`))
	if p := login.ProbeModels(context.Background(), login.ProbeClient, base, ""); p.State != login.Reachable || len(p.Models) != 0 || !strings.Contains(p.Message, "lists no models") {
		t.Fatalf("probe = %+v, want reachable with a message", p)
	}
}

func TestAProbeSaysPlainlyWhyItCouldntReachTheServer(t *testing.T) {
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refused := closed.Addr().String()
	_ = closed.Close()

	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = silent.Close() })

	cases := []struct{ name, base, want string }{
		{"a name that doesn't resolve", "http://model-server.invalid/v1", "doesn't resolve from a workspace"},
		{"a closed port", "http://" + refused + "/v1", "refused the connection"},
		{"a refusal, which a NetworkPolicy also sends", "http://" + refused + "/v1", "isolation.modelEndpoints"},
		{"a server that never answers", "http://" + silent.Addr().String() + "/v1", "isolation.modelEndpoints"},
	}
	for _, c := range cases {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		p := login.ProbeModels(ctx, login.ProbeClient, c.base, "")
		cancel()
		if p.State != login.Unreachable || !strings.Contains(p.Message, c.want) {
			t.Errorf("%s: %+v, want unreachable saying %q", c.name, p, c.want)
		}
	}
}

func TestAProbeResultFitsATerminationMessageAndSaysHowManyItLeftOut(t *testing.T) {
	models := make([]string, 500)
	for i := range models {
		models[i] = fmt.Sprintf("org/a-rather-long-model-name-%03d", i)
	}
	raw := login.ModelProbe{State: login.Reachable, Models: models}.Encode()
	if len(raw) > 4096 {
		t.Fatalf("encoded %d bytes, more than a termination message holds", len(raw))
	}
	p, err := login.ParseModelProbe(string(raw))
	if err != nil || len(p.Models) == 0 || len(p.Models)+p.More != 500 {
		t.Fatalf("parsed %d models and %d more (%v), want 500 in all", len(p.Models), p.More, err)
	}
}

func TestTheAPIRefusesAProbeResultThatIsntOne(t *testing.T) {
	for _, raw := range []string{
		"",
		"not json",
		`{"state":"great"}`,
		`{"state":"reachable","models":["has space"]}`,
		`{"state":"reachable","more":-1}`,
		`{"state":"unreachable","message":"line\nbreak"}`,
		`{"state":"reachable","extra":1}`,
		`{"state":"reachable","message":"` + strings.Repeat("x", 600) + `"}`,
	} {
		if _, err := login.ParseModelProbe(raw); err == nil {
			t.Errorf("ParseModelProbe(%q) succeeded", raw)
		}
	}
}

func TestAModelIDIsOnePrintableUTF8Word(t *testing.T) {
	for id, want := range map[string]bool{
		"Qwen/Qwen3-Coder-30B-A3B-Instruct": true,
		"llama3.1:8b":                       true,
		"":                                  false,
		"has space":                         false,
		"bad\xffbytes":                      false,
		strings.Repeat("a", 257):            false,
	} {
		if got := login.ValidModelID(id); got != want {
			t.Errorf("ValidModelID(%q) = %v, want %v", id, got, want)
		}
	}
}
