package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const modelKey = "sk-lab-secret"

func modelHarness(t *testing.T) *webHarness {
	t.Helper()
	h := newWebHarness(t, webSecret)
	h.service.LoginPods = sandbox.NewLoginPods(h.kube, namespace)
	return h
}

func decodeModelServers(t *testing.T, body string) api.ModelServerList {
	t.Helper()
	var list api.ModelServerList
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return list
}

func envSecret(t *testing.T, h *webHarness, user string) *corev1.Secret {
	t.Helper()
	secret, err := h.kube.CoreV1().Secrets(namespace).Get(context.Background(), "hatch-env-"+user, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return secret
}

func probeJob(t *testing.T, h *webHarness, user string) *batchv1.Job {
	t.Helper()
	job, err := h.kube.BatchV1().Jobs(namespace).Get(context.Background(), control.ModelProbeJobName(workspace.Name(user)), metav1.GetOptions{})
	if err != nil {
		return nil
	}
	return job
}

// finishProbe stands in for the Job controller, kubelet and garbage
// collector: the probe pod, the only one, ends with message as its
// termination message.
func finishProbe(t *testing.T, h *webHarness, job *batchv1.Job, message string) {
	t.Helper()
	ctx := context.Background()
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: job.Name + "-pod", Labels: map[string]string{batchv1.JobNameLabel: job.Name},
			OwnerReferences:   []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Name: job.Name, UID: job.UID, Controller: new(true)}},
			CreationTimestamp: metav1.Now(),
		},
		Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: "probe", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: message}}}}},
	}
	_ = h.kube.CoreV1().Pods(namespace).Delete(ctx, pod.Name, metav1.DeleteOptions{})
	if _, err := h.kube.CoreV1().Pods(namespace).Create(ctx, pod, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	job.Status.Succeeded = 1
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
	if _, err := h.kube.BatchV1().Jobs(namespace).UpdateStatus(ctx, job, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestAModelServerGoesToEveryWorkspaceWithItsKeyOnlyInTheEnvironment(t *testing.T) {
	h := modelHarness(t)
	ada, bob := h.browser(t), h.browser(t)
	ada.signIn("ada-sub")
	bob.signIn("bob-sub")

	status, body, _ := ada.do(http.MethodPost, "/api/model-servers", `{"name":"vllm-lab","baseURL":"http://vllm.inference.svc:8000/v1/","apiKey":"`+modelKey+`"}`)
	list := decodeModelServers(t, body)
	if status != http.StatusCreated || len(list.Servers) != 1 || list.Servers[0].BaseURL != "http://vllm.inference.svc:8000/v1" || !list.Servers[0].Key ||
		list.Check == nil || list.Check.State != control.CheckRunning || strings.Contains(body, modelKey) {
		t.Fatalf("POST /api/model-servers: %d %s, want the server saved with a key and a check running, never the key", status, body)
	}

	job := probeJob(t, h, "ada")
	pod := job.Spec.Template.Spec
	ct := pod.Containers[0]
	if job.Labels[workspace.Label] != "true" || job.Spec.Template.Labels[workspace.OwnerLabel] != "ada" || job.Spec.Template.Labels[workspace.Label] != "true" ||
		strings.Join(ct.Command, " ") != "/usr/bin/tini -- hatch-login --models http://vllm.inference.svc:8000/v1" ||
		ct.TerminationMessagePolicy != corev1.TerminationMessageReadFile {
		t.Fatalf("probe job = %+v, want a workspace-labeled pod running hatch-login --models", job)
	}
	keyRef := ct.Env[len(ct.Env)-1]
	if keyRef.Name != login.ProbeKeyEnv || keyRef.ValueFrom == nil || keyRef.ValueFrom.SecretKeyRef.Name != "hatch-env-ada" || keyRef.ValueFrom.SecretKeyRef.Key != "HATCH_MODEL_VLLM_LAB_KEY" {
		t.Fatalf("probe key env = %+v, want a reference to ada's environment Secret", keyRef)
	}

	secret := envSecret(t, h, "ada")
	if string(secret.Data["HATCH_MODEL_VLLM_LAB_KEY"]) != modelKey {
		t.Fatalf("ada's environment = %v, want the key as HATCH_MODEL_VLLM_LAB_KEY", secret.Data)
	}
	if _, ok := secret.Data[control.OpenCodeConfigEnv]; ok {
		t.Fatalf("ada's environment has an OpenCode config before any model is picked: %s", secret.Data[control.OpenCodeConfigEnv])
	}

	finishProbe(t, h, job, `{"state":"reachable","models":["Qwen/Qwen3-Coder-30B","llama3.1:8b"]}`)
	_, body, _ = ada.do(http.MethodGet, "/api/model-servers", "")
	if list := decodeModelServers(t, body); list.Check == nil || list.Check.State != "reachable" || strings.Join(list.Check.Models, ",") != "Qwen/Qwen3-Coder-30B,llama3.1:8b" {
		t.Fatalf("GET after the check: %s, want reachable with both models", body)
	}
	if _, body, _ := bob.do(http.MethodGet, "/api/model-servers", ""); strings.Contains(body, "vllm") {
		t.Fatalf("bob sees ada's model server: %s", body)
	}

	if status, body, _ := ada.do(http.MethodPut, "/api/model-servers/vllm-lab/models", `{"models":["Qwen/Qwen3-Coder-30B"]}`); status != http.StatusOK || !strings.Contains(body, `"models":["Qwen/Qwen3-Coder-30B"]`) {
		t.Fatalf("PUT models: %d %s", status, body)
	}
	config := string(envSecret(t, h, "ada").Data[control.OpenCodeConfigEnv])
	want := `{"$schema":"https://opencode.ai/config.json","providers":{"vllm-lab":{"name":"vllm-lab","package":"@opencode/ai/providers/openai-compatible","settings":{"baseURL":"http://vllm.inference.svc:8000/v1"},"env":["HATCH_MODEL_VLLM_LAB_KEY"],"models":{"Qwen/Qwen3-Coder-30B":{"name":"Qwen/Qwen3-Coder-30B"}}}}}`
	if config != want {
		t.Fatalf("OpenCode config =\n%s\nwant\n%s", config, want)
	}

	if _, body, _ := ada.do(http.MethodGet, "/api/env", ""); strings.Contains(body, "HATCH_") {
		t.Errorf("the credentials list shows hatch's own variables: %s", body)
	}

	if status, body, _ := ada.do(http.MethodDelete, "/api/model-servers/vllm-lab", ""); status != http.StatusOK || strings.Contains(body, "vllm-lab") {
		t.Fatalf("DELETE: %d %s", status, body)
	}
	secret = envSecret(t, h, "ada")
	if _, ok := secret.Data["HATCH_MODEL_VLLM_LAB_KEY"]; ok {
		t.Errorf("the key outlived its server")
	}
	if _, ok := secret.Data[control.OpenCodeConfigEnv]; ok {
		t.Errorf("the OpenCode config outlived the last server")
	}
	if status, _, _ := ada.do(http.MethodDelete, "/api/model-servers/vllm-lab", ""); status != http.StatusNotFound {
		t.Errorf("DELETE again: %d, want 404", status)
	}
}

func TestAKeylessServerGetsNoEnvAndReAddingKeepsItsModels(t *testing.T) {
	h := modelHarness(t)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/model-servers", `{"name":"ollama","baseURL":"http://10.1.10.50:11434/v1"}`)
	if env := probeJob(t, h, "ada").Spec.Template.Spec.Containers[0].Env; env[len(env)-1].Name == login.ProbeKeyEnv {
		t.Fatalf("a keyless server's probe references a key: %+v", env)
	}
	ada.do(http.MethodPut, "/api/model-servers/ollama/models", `{"models":["qwen3:8b"]}`)
	if config := string(envSecret(t, h, "ada").Data[control.OpenCodeConfigEnv]); strings.Contains(config, `"env"`) || !strings.Contains(config, `"qwen3:8b"`) {
		t.Fatalf("OpenCode config = %s, want the model and no env", config)
	}

	_, body, _ := ada.do(http.MethodPost, "/api/model-servers", `{"name":"ollama","baseURL":"http://10.1.10.50:11434/v1","apiKey":"k"}`)
	if list := decodeModelServers(t, body); len(list.Servers) != 1 || strings.Join(list.Servers[0].Models, ",") != "qwen3:8b" || !list.Servers[0].Key {
		t.Fatalf("re-adding with a key: %s, want one server with its model and a key", body)
	}
	_, body, _ = ada.do(http.MethodPost, "/api/model-servers", `{"name":"ollama","baseURL":"http://10.1.10.51:11434/v1"}`)
	if list := decodeModelServers(t, body); len(list.Servers[0].Models) != 0 || list.Servers[0].Key {
		t.Fatalf("re-adding at another URL: %s, want no models and no key", body)
	}
	if _, ok := envSecret(t, h, "ada").Data["HATCH_MODEL_OLLAMA_KEY"]; ok {
		t.Errorf("a server re-added without a key kept the old one")
	}
}

func TestTheAPIRefusesABadModelServerAndExplainsAFailedCheck(t *testing.T) {
	h := modelHarness(t)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	for _, body := range []string{
		`{"name":"Lab","baseURL":"http://x/v1"}`,
		`{"name":"opencode","baseURL":"http://x/v1"}`,
		`{"name":"lab","baseURL":"file:///etc/passwd"}`,
		`{"name":"lab","baseURL":"http://user:pw@x/v1"}`,
		`{"name":"lab","baseURL":"http://x/v1?key=1"}`,
		`{"name":"lab","baseURL":"vllm:8000/v1"}`,
		`{"name":"lab","baseURL":"http://x/v1","apiKey":"two\nlines"}`,
		`{"name":"lab","baseURL":"http://x/v1","extra":true}`,
	} {
		if status, out, _ := ada.do(http.MethodPost, "/api/model-servers", body); status != http.StatusBadRequest {
			t.Errorf("POST %s: %d %s, want 400", body, status, out)
		}
	}
	if job := probeJob(t, h, "ada"); job != nil {
		t.Fatalf("a refused server started a probe: %s", job.Name)
	}

	ada.do(http.MethodPost, "/api/model-servers", `{"name":"lab","baseURL":"http://10.1.10.50:8000/v1"}`)
	if status, out, _ := ada.do(http.MethodPut, "/api/model-servers/lab/models", `{"models":["has space"]}`); status != http.StatusBadRequest {
		t.Errorf("a model ID with a space: %d %s, want 400", status, out)
	}
	finishProbe(t, h, probeJob(t, h, "ada"), "panic: not a probe result")
	_, body, _ := ada.do(http.MethodGet, "/api/model-servers", "")
	if list := decodeModelServers(t, body); list.Check == nil || list.Check.State != control.CheckFailed || !strings.Contains(list.Check.Message, "older than this hatch") {
		t.Fatalf("a probe pod that wrote no result: %s, want failed", body)
	}

	if status, _, _ := ada.do(http.MethodPost, "/api/model-servers/lab/check", ""); status != http.StatusOK {
		t.Fatalf("check again: %d", status)
	}
	finishProbe(t, h, probeJob(t, h, "ada"), string(login.ModelProbe{State: login.Unreachable, Message: "Workspaces can't reach 10.1.10.50:8000: it didn't answer within 10s."}.Encode()))
	_, body, _ = ada.do(http.MethodGet, "/api/model-servers", "")
	if list := decodeModelServers(t, body); list.Check.State != "unreachable" || !strings.Contains(list.Check.Message, "can't reach") {
		t.Fatalf("an unreachable server: %s", body)
	}
}
