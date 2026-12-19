package control

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

// A ModelServer is an OpenAI-compatible model server, such as vLLM,
// llama.cpp, Ollama or LM Studio, that OpenCode uses in every one of a User's
// workspaces. Its API key, when it has one, is the variable KeyEnv in the
// User's environment Secret: the OpenCode config names the variable and never
// holds the key.
type ModelServer struct {
	Name    string   `json:"name"`
	BaseURL string   `json:"baseURL"`
	Models  []string `json:"models"`
	Key     bool     `json:"key"`
}

type ModelServerInput struct {
	Name    string `json:"name" jsonschema:"1 to 32 lowercase letters, digits and hyphens, such as vllm-lab; OpenCode lists its models as <name>/<model>"`
	BaseURL string `json:"baseURL" jsonschema:"the server's OpenAI-compatible base URL, ending in /v1, such as http://vllm.example.internal:8000/v1"`
	APIKey  string `json:"apiKey,omitempty" jsonschema:"the server's API key, if it needs one"`
}

type ModelsInput struct {
	Models []string `json:"models"`
}

const (
	MaxModelServers = 16
	MaxServerModels = 64
	maxBaseURL      = 2048
	maxAPIKey       = 8 << 10

	// ModelServersAnnotation on the User's environment Secret lists the
	// User's model servers, without their keys.
	ModelServersAnnotation = "hatch.harville.dev/model-servers"
	// OpenCodeConfigEnv is the key of the User's environment Secret that
	// holds the OpenCode config of the model servers. Each session points
	// OPENCODE_CONFIG at its file instead of exporting it.
	OpenCodeConfigEnv = "HATCH_OPENCODE_CONFIG"

	modelProbePrefix   = "hatch-models-"
	modelProbeDeadline = 2 * time.Minute
	openAICompatible   = "@opencode/ai/providers/openai-compatible"
)

var (
	modelServerName = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,30}[a-z0-9])?$`)

	ErrModelServerName  = errors.New("a model server's name is 1 to 32 lowercase letters, digits and hyphens, starting with a letter, such as vllm-lab; OpenCode lists its models as <name>/<model>")
	ErrModelServerTaken = errors.New("opencode is OpenCode's own provider; pick another name")
	ErrBaseURL          = fmt.Errorf("the base URL must be an http:// or https:// URL of at most %d characters with no user, query or fragment, such as http://vllm.example.internal:8000/v1", maxBaseURL)
	ErrAPIKey           = fmt.Errorf("the API key must be one line of at most %d KiB", maxAPIKey>>10)
	ErrModelIDs         = fmt.Errorf("pick at most %d models, each its ID from the server's /v1/models: printable, with no spaces", MaxServerModels)
	ErrTooManyServers   = fmt.Errorf("you have %d model servers, the most hatch keeps; remove one first", MaxModelServers)
	ErrNoModelServer    = errors.New("you have no model server with that name")
	ErrModelsTooLarge   = fmt.Errorf("your model servers' names, URLs and models come to more than %d KiB, the most hatch keeps; pick fewer models", maxModelServersRecord>>10)
)

// ParseModelServer checks a model server to add and returns it with its API
// key, which goes only to the User's environment Secret.
func ParseModelServer(in ModelServerInput) (ModelServer, string, error) {
	name := strings.TrimSpace(in.Name)
	if !modelServerName.MatchString(name) {
		return ModelServer{}, "", fmt.Errorf("%q: %w", name, ErrModelServerName)
	}
	if name == "opencode" {
		return ModelServer{}, "", ErrModelServerTaken
	}
	base, err := ParseBaseURL(in.BaseURL)
	if err != nil {
		return ModelServer{}, "", err
	}
	key := strings.TrimSpace(in.APIKey)
	if len(key) > maxAPIKey || strings.IndexFunc(key, unicode.IsControl) >= 0 {
		return ModelServer{}, "", ErrAPIKey
	}
	return ModelServer{Name: name, BaseURL: base, Models: []string{}, Key: key != ""}, key, nil
}

// ParseBaseURL checks an OpenAI-compatible server's base URL and drops its
// trailing slash.
func ParseBaseURL(s string) (string, error) {
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err != nil || len(s) > maxBaseURL || strings.IndexFunc(s, unicode.IsControl) >= 0 ||
		(u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(s, "#") {
		return "", fmt.Errorf("%q: %w", s, ErrBaseURL)
	}
	return strings.TrimRight(s, "/"), nil
}

// ParseModelIDs checks the models picked for a server, once each, in order.
func ParseModelIDs(ids []string) ([]string, error) {
	models := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if !login.ValidModelID(id) {
			return nil, fmt.Errorf("%q: %w", id, ErrModelIDs)
		}
		if !slices.Contains(models, id) {
			models = append(models, id)
		}
	}
	if len(models) > MaxServerModels {
		return nil, ErrModelIDs
	}
	return models, nil
}

// KeyEnv is the variable that holds s's API key in every session.
func (s ModelServer) KeyEnv() string {
	return "HATCH_MODEL_" + strings.ToUpper(strings.ReplaceAll(s.Name, "-", "_")) + "_KEY"
}

// ReadModelServers reads the model servers recorded on a User's environment
// Secret, dropping any an administrator's edit left invalid.
func ReadModelServers(annotations map[string]string) []ModelServer {
	var recorded []ModelServer
	if json.Unmarshal([]byte(annotations[ModelServersAnnotation]), &recorded) != nil {
		return []ModelServer{}
	}
	servers := make([]ModelServer, 0, len(recorded))
	for _, s := range recorded {
		parsed, _, err := ParseModelServer(ModelServerInput{Name: s.Name, BaseURL: s.BaseURL})
		models, merr := ParseModelIDs(s.Models)
		if err != nil || merr != nil || slices.ContainsFunc(servers, func(o ModelServer) bool { return o.Name == parsed.Name }) {
			continue
		}
		parsed.Models, parsed.Key = models, s.Key
		servers = append(servers, parsed)
	}
	return servers
}

// maxModelServersRecord keeps ModelServersAnnotation, and the OpenCode config
// beside it, well under Kubernetes' 256 KiB for all of a Secret's annotations.
const maxModelServersRecord = 64 << 10

// ModelServersRecord is what ModelServersAnnotation holds for servers.
func ModelServersRecord(servers []ModelServer) (string, error) {
	out, err := json.Marshal(servers)
	if err != nil {
		panic(err)
	}
	if len(out) > maxModelServersRecord {
		return "", ErrModelsTooLarge
	}
	return string(out), nil
}

type openCodeProvider struct {
	Name     string                       `json:"name"`
	Package  string                       `json:"package"`
	Settings map[string]string            `json:"settings"`
	Env      []string                     `json:"env,omitempty"`
	Models   map[string]map[string]string `json:"models"`
}

// OpenCodeConfig is the OpenCode config that gives every session the servers
// that have models picked, each through OpenCode's OpenAI-compatible
// provider, or nil when none has. It names each key's variable, never the key.
func OpenCodeConfig(servers []ModelServer) []byte {
	providers := map[string]openCodeProvider{}
	for _, s := range servers {
		if len(s.Models) == 0 {
			continue
		}
		p := openCodeProvider{Name: s.Name, Package: openAICompatible, Settings: map[string]string{"baseURL": s.BaseURL}, Models: map[string]map[string]string{}}
		if s.Key {
			p.Env = []string{s.KeyEnv()}
		}
		for _, m := range s.Models {
			p.Models[m] = map[string]string{"name": m}
		}
		providers[s.Name] = p
	}
	if len(providers) == 0 {
		return nil
	}
	out, err := json.Marshal(map[string]any{"$schema": "https://opencode.ai/config.json", "providers": providers})
	if err != nil {
		panic(err)
	}
	return out
}

// ModelProbeJobName is the one model probe Job owner may have.
func ModelProbeJobName(owner workspace.Name) string {
	return modelProbePrefix + string(owner)
}

// ModelProbeJob renders the Job whose pod asks s for its models from where a
// workspace of owner's would, under the workspace NetworkPolicy, with s's key
// from owner's environment Secret. Its pod writes the answer as its
// termination message.
func (c Config) ModelProbeJob(owner workspace.Name, s ModelServer) (*batchv1.Job, error) {
	name := ModelProbeJobName(owner)
	if errs := validation.IsDNS1123Label(name); len(errs) > 0 {
		return nil, fmt.Errorf("model probe job %s: %s; a username of at most %d characters can check model servers", name, errs[0], validation.DNS1123LabelMaxLength-len(modelProbePrefix))
	}
	pod, _ := c.helperPod()
	ct := &pod.Containers[0]
	ct.Name = "probe"
	ct.Command = []string{"/usr/bin/tini", "--", "hatch-login", "--models", s.BaseURL}
	ct.TerminationMessagePolicy = corev1.TerminationMessageReadFile
	if s.Key {
		optional := true
		ct.Env = append(ct.Env, corev1.EnvVar{Name: login.ProbeKeyEnv, ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
			LocalObjectReference: corev1.LocalObjectReference{Name: EnvSecret(owner)}, Key: s.KeyEnv(), Optional: &optional,
		}}})
	}
	return helperJob(name, owner, map[string]string{workspace.ModelProbeLabel: s.Name}, nil, pod, modelProbeDeadline), nil
}

// ModelCheck is how a model server's latest probe went: checking while its
// pod runs, a login.ProbeState once it answered, or failed when it ended
// without an answer.
type ModelCheck struct {
	Server  string   `json:"server"`
	State   string   `json:"state"`
	Models  []string `json:"models,omitempty"`
	More    int      `json:"more,omitempty"`
	Message string   `json:"message,omitempty"`
}

const (
	CheckRunning = "checking"
	CheckFailed  = "failed"
)

// ViewModelCheck reads a probe Job and its pod's termination message.
func ViewModelCheck(job *batchv1.Job, message string) ModelCheck {
	check := ModelCheck{Server: job.Labels[workspace.ModelProbeLabel], State: CheckRunning}
	if !JobFinished(job) {
		return check
	}
	probe, err := login.ParseModelProbe(message)
	if err != nil {
		check.State, check.Message = CheckFailed, "The check pod ended without an answer. The workspace image may be older than this hatch; ask your administrator."
		if failed := condition(job, batchv1.JobFailed); failed != nil && failed.Reason == batchv1.JobReasonDeadlineExceeded {
			check.Message = "The check pod didn't finish in time. Try again; if it keeps happening, ask your administrator whether workspaces can start."
		}
		return check
	}
	check.State, check.Models, check.More, check.Message = string(probe.State), probe.Models, probe.More, probe.Message
	return check
}
