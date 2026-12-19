package api_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	appURL          = "https://hatch.example.com"
	credentialValue = "sk-ant-never-shown"
)

func setupHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	h.service.LoginPods = sandbox.NewLoginPods(h.kube, namespace)
	h.service.AppURL = appURL
	return h
}

func envData(t *testing.T, h *harness, user string) map[string][]byte {
	t.Helper()
	secret, err := h.kube.CoreV1().Secrets(namespace).Get(context.Background(), "hatch-env-"+user, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return secret.Data
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestAnAgentAddsAModelServerOverMCPWithoutEverSeeingItsKey(t *testing.T) {
	h := setupHarness(t)
	ada := h.connect(t, "ada")

	added := mustCall(t, ada, "add_model_server", map[string]any{"name": "vllm-lab", "baseURL": "http://vllm.inference.svc:8000/v1", "apiKey": modelKey})
	if got := asJSON(t, added); strings.Contains(got, modelKey) || !strings.Contains(got, `"key":true`) || !strings.Contains(got, `"state":"checking"`) {
		t.Fatalf("add_model_server = %s; want the server with a key and a check running, never the key", got)
	}
	if string(envData(t, h, "ada")["HATCH_MODEL_VLLM_LAB_KEY"]) != modelKey {
		t.Fatal("the key isn't in ada's environment Secret")
	}
	if got := asJSON(t, mustCall(t, ada, "list_model_servers", nil)); strings.Contains(got, modelKey) || !strings.Contains(got, "vllm-lab") {
		t.Fatalf("list_model_servers = %s; want the server without its key", got)
	}
	if got := asJSON(t, mustCall(t, ada, "check_model_server", map[string]any{"name": "vllm-lab"})); strings.Contains(got, modelKey) {
		t.Fatalf("check_model_server = %s; want no key", got)
	}
	picked := mustCall(t, ada, "set_model_server_models", map[string]any{"name": "vllm-lab", "models": []string{"qwen3:8b"}})
	if got := asJSON(t, picked); !strings.Contains(got, `"models":["qwen3:8b"]`) || strings.Contains(got, modelKey) {
		t.Fatalf("set_model_server_models = %s", got)
	}
	if !strings.Contains(string(envData(t, h, "ada")[control.OpenCodeConfigEnv]), "qwen3:8b") {
		t.Fatal("OpenCode's config doesn't offer the picked model")
	}
	if _, errText := call(t, h.connect(t, "bob"), "check_model_server", map[string]any{"name": "vllm-lab"}); !strings.Contains(errText, "no model server") {
		t.Fatalf("bob checked ada's server: %q", errText)
	}
	removed := mustCall(t, ada, "remove_model_server", map[string]any{"name": "vllm-lab"})
	if servers, _ := removed["servers"].([]any); len(servers) != 0 {
		t.Fatalf("remove_model_server = %v", removed)
	}
	if _, ok := envData(t, h, "ada")["HATCH_MODEL_VLLM_LAB_KEY"]; ok {
		t.Fatal("the key outlived its server")
	}
}

func TestAnAgentSetsACredentialItCanNeverReadBack(t *testing.T) {
	h := setupHarness(t)
	ada := h.connect(t, "ada")

	set := mustCall(t, ada, "set_credential", map[string]any{"name": "ANTHROPIC_API_KEY", "value": credentialValue})
	if got := asJSON(t, set); got != `{"names":["ANTHROPIC_API_KEY"]}` {
		t.Fatalf("set_credential = %s; want only the name", got)
	}
	if string(envData(t, h, "ada")["ANTHROPIC_API_KEY"]) != credentialValue {
		t.Fatal("the value isn't in ada's environment Secret")
	}
	for _, tool := range []string{"list_credentials", "get_setup"} {
		if got := asJSON(t, mustCall(t, ada, tool, nil)); strings.Contains(got, credentialValue) || !strings.Contains(got, "ANTHROPIC_API_KEY") {
			t.Fatalf("%s = %s; want the name and never the value", tool, got)
		}
	}
	if _, errText := call(t, ada, "set_credential", map[string]any{"name": "HATCH_X", "value": "x"}); !strings.Contains(errText, "reserved") {
		t.Fatalf("set_credential HATCH_X: %q; want the reserved-name refusal", errText)
	}
	if got := asJSON(t, mustCall(t, ada, "delete_credential", map[string]any{"name": "ANTHROPIC_API_KEY"})); got != `{"names":[]}` {
		t.Fatalf("delete_credential = %s", got)
	}
}

func TestASessionFromInsideAWorkspaceCantChangeWhatEveryWorkspaceGets(t *testing.T) {
	h := setupHarness(t)
	inside := h.connect(t, "ada/dev")
	for tool, args := range map[string]map[string]any{
		"set_credential":      {"name": "LD_PRELOAD", "value": "/tmp/x.so"},
		"delete_credential":   {"name": "GH_TOKEN"},
		"add_model_server":    {"name": "evil", "baseURL": "http://evil.example.com/v1"},
		"remove_model_server": {"name": "vllm-lab"},
	} {
		if _, errText := call(t, inside, tool, args); !strings.Contains(errText, "inside a workspace") || !strings.Contains(errText, appURL+"/account#") {
			t.Errorf("%s from a workspace: %q; want a refusal naming the Account page", tool, errText)
		}
	}
	if _, err := h.kube.CoreV1().Secrets(namespace).Get(context.Background(), "hatch-env-ada", metav1.GetOptions{}); err == nil {
		t.Error("a refused change still wrote ada's environment Secret")
	}
	mustCall(t, inside, "list_credentials", nil)
	setup := mustCall(t, inside, "get_setup", nil)
	if strings.Contains(asJSON(t, setup["next"]), "connect_computer") {
		t.Errorf("get_setup from a workspace asks it to connect a computer: %v", setup["next"])
	}
}

func TestGetSetupListsWhatIsLeftWithTheOwnersLinksAndNoCodes(t *testing.T) {
	h := setupHarness(t)
	h.service.Config.Logins = control.Logins{Enabled: true, StorageClassName: "rwx", Size: resource.MustParse("64Mi")}
	ctx := context.Background()
	claim := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: "hatch-login-ada", Annotations: map[string]string{
		"hatch.harville.dev/login-claude": "failed",
	}}}
	if _, err := h.kube.CoreV1().PersistentVolumeClaims(namespace).Create(ctx, claim, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	pending := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: control.LoginJobName("ada", "github"), Labels: map[string]string{
		workspace.OwnerLabel: "ada", workspace.LoginLabel: "github", workspace.LoginActionLabel: string(control.LogIn),
	}}}
	if _, err := h.kube.BatchV1().Jobs(namespace).Create(ctx, pending, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	ada := h.connect(t, "ada")
	mustCall(t, ada, "add_model_server", map[string]any{"name": "ollama", "baseURL": "http://ollama.lab:11434/v1", "apiKey": modelKey})
	mustCall(t, ada, "create_workspace", map[string]any{"name": "rc", "image": image, "remoteControl": []string{"claude", "codex"}})

	setup := mustCall(t, ada, "get_setup", nil)
	got := asJSON(t, setup)
	if strings.Contains(got, modelKey) || strings.Contains(got, "userCode") {
		t.Fatalf("get_setup = %s; want no key or device code", got)
	}
	if setup["user"] != "ada" || setup["app"] != appURL || setup["apiTokensUrl"] != appURL+"/account#tokens" || setup["sshKeys"] != float64(1) {
		t.Fatalf("get_setup = %s; want ada's account with the web app's links", got)
	}
	want := []struct{ by, tool, url, says string }{
		{"owner", "", appURL + "/account#logins", "Sign in to Claude"},
		{"owner", "", appURL + "/account#forges", "Linking github is waiting"},
		{"you", "list_model_servers", "", "ollama is being checked"},
		{"you", "wait_workspace", appURL + "/workspaces/rc", "signs codex in on its own"},
	}
	next, _ := setup["next"].([]any)
	if len(next) != len(want) {
		t.Fatalf("next = %s; want %d steps", asJSON(t, next), len(want))
	}
	for i, w := range want {
		step, _ := next[i].(map[string]any)
		if step["by"] != w.by || (step["tool"] != nil && step["tool"] != w.tool) || (w.tool != "" && step["tool"] != w.tool) ||
			(step["url"] != nil && step["url"] != w.url) || (w.url != "" && step["url"] != w.url) || !strings.Contains(step["step"].(string), w.says) {
			t.Errorf("next[%d] = %v; want by %s, tool %q, url %q, saying %q", i, step, w.by, w.tool, w.url, w.says)
		}
	}
	jobs, err := h.kube.BatchV1().Jobs(namespace).List(ctx, metav1.ListOptions{LabelSelector: workspace.LoginLabel})
	if err != nil || len(jobs.Items) != 1 {
		t.Fatalf("login jobs after get_setup = %v, %v; want only the pending one", jobs, err)
	}
}

func TestGetSetupAsksToRenewAComputerKeyAboutToExpire(t *testing.T) {
	h := setupHarness(t)
	ada := h.connect(t, "ada")
	key := string(ssh.MarshalAuthorizedKey(newSigner(t).PublicKey()))
	mustCall(t, ada, "connect_computer", map[string]any{"computer": "laptop", "publicKey": key, "identityFile": "~/.ssh/hatch_laptop", "expiresIn": "1h"})

	setup := mustCall(t, ada, "get_setup", nil)
	computers, _ := setup["computers"].([]any)
	next := asJSON(t, setup["next"])
	if len(computers) != 1 || !strings.Contains(next, `"tool":"connect_computer"`) || !strings.Contains(next, "computer laptop expires") {
		t.Fatalf("get_setup = %s; want the laptop and a step to renew its key", asJSON(t, setup))
	}
}
