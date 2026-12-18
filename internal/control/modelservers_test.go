package control_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Harville-Labs/hatch/internal/control"
)

func TestABaseURLIsAnHTTPURLWithNoCredentialsOrQuery(t *testing.T) {
	ok := map[string]string{
		"http://vllm.inference.svc.cluster.local:8000/v1": "http://vllm.inference.svc.cluster.local:8000/v1",
		" https://vllm.int.example.com/v1/ ":              "https://vllm.int.example.com/v1",
		"http://10.1.10.50:11434/v1":                      "http://10.1.10.50:11434/v1",
	}
	for in, want := range ok {
		if got, err := control.ParseBaseURL(in); err != nil || got != want {
			t.Errorf("ParseBaseURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "vllm:8000/v1", "ftp://x/v1", "http:///v1", "http://u:p@x/v1", "http://x/v1?a=1", "http://x/v1#f", "http://x/v1?", "http://x/\nv1"} {
		if _, err := control.ParseBaseURL(in); !errors.Is(err, control.ErrBaseURL) {
			t.Errorf("ParseBaseURL(%q) = %v, want ErrBaseURL", in, err)
		}
	}
}

func TestEachServersKeyHasItsOwnVariable(t *testing.T) {
	if got := (control.ModelServer{Name: "vllm-lab-2"}).KeyEnv(); got != "HATCH_MODEL_VLLM_LAB_2_KEY" {
		t.Fatalf("KeyEnv = %s", got)
	}
}

func TestRecordedModelServersSurviveOnlyWhenValid(t *testing.T) {
	record := `[{"name":"lab","baseURL":"http://x/v1","models":["m"],"key":true},` +
		`{"name":"lab","baseURL":"http://dup/v1","models":[]},` +
		`{"name":"Bad","baseURL":"http://x/v1","models":[]},` +
		`{"name":"lan","baseURL":"javascript:alert(1)","models":[]},` +
		`{"name":"odd","baseURL":"http://x/v1","models":["has space"]}]`
	servers := control.ReadModelServers(map[string]string{control.ModelServersAnnotation: record})
	if len(servers) != 1 || servers[0].Name != "lab" || !servers[0].Key || servers[0].BaseURL != "http://x/v1" {
		t.Fatalf("ReadModelServers = %+v, want only the first lab", servers)
	}
	if got := control.ReadModelServers(map[string]string{control.ModelServersAnnotation: "not json"}); len(got) != 0 {
		t.Fatalf("an unreadable record gave %+v", got)
	}
}

func TestOpenCodeGetsOnlyServersWithModels(t *testing.T) {
	if control.OpenCodeConfig([]control.ModelServer{{Name: "lab", BaseURL: "http://x/v1", Models: []string{}}}) != nil {
		t.Fatal("a server with no models made a config")
	}
	config := string(control.OpenCodeConfig([]control.ModelServer{
		{Name: "lab", BaseURL: "http://x/v1", Models: []string{"m"}},
		{Name: "idle", BaseURL: "http://y/v1", Models: []string{}},
	}))
	if !strings.Contains(config, `"lab":{`) || strings.Contains(config, "idle") || strings.Contains(config, `"env"`) {
		t.Fatalf("config = %s, want lab only, with no env", config)
	}
}

func TestAProbeRunsAsAWorkspaceUnderItsRuntimeClass(t *testing.T) {
	c := newConfig(t)
	job, err := c.ModelProbeJob("ada", control.ModelServer{Name: "lab", BaseURL: "http://x/v1"})
	if err != nil {
		t.Fatal(err)
	}
	pod := job.Spec.Template.Spec
	if pod.RuntimeClassName == nil || *pod.RuntimeClassName != c.RuntimeClassName || *pod.AutomountServiceAccountToken || *job.Spec.BackoffLimit != 0 {
		t.Fatalf("probe pod = %+v, want the workspace RuntimeClass, no token and no retries", pod)
	}
	if _, err := c.ModelProbeJob("a-username-far-too-long-for-a-probe-jobs-name-to-hold-it", control.ModelServer{Name: "lab", BaseURL: "http://x/v1"}); err == nil {
		t.Fatal("a probe Job name past 63 characters was rendered")
	}
}

func TestTooManyLongModelIDsAreRefusedBeforeTheyOutgrowTheSecretsAnnotations(t *testing.T) {
	models := make([]string, control.MaxServerModels)
	for i := range models {
		models[i] = fmt.Sprintf("%0256d", i)
	}
	servers := make([]control.ModelServer, control.MaxModelServers)
	for i := range servers {
		servers[i] = control.ModelServer{Name: fmt.Sprintf("lab-%d", i), BaseURL: "http://x/v1", Models: models}
	}
	if _, err := control.ModelServersRecord(servers); !errors.Is(err, control.ErrModelsTooLarge) {
		t.Fatalf("%d servers of %d long models: %v, want ErrModelsTooLarge", len(servers), len(models), err)
	}
	if _, err := control.ModelServersRecord(servers[:1]); err != nil {
		t.Fatalf("one server: %v", err)
	}
}
