package control_test

import (
	"os"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/api/equality"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
	"sigs.k8s.io/yaml"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
)

const settings = `
images:
  allowed: [ghcr.io/harville-labs/hatch/workspace, docker.io/library/debian:13]
  buildBase: ghcr.io/harville-labs/hatch/workspace
  buildRepository: registry.example.com/hatch/built
  pushSecret: hatch-push
builds: {wait: 50s, insecureRegistry: false}
sizes:
  small: {cpu: "1", memory: 2Gi, requests: {cpu: 500m}}
  medium: {cpu: "2", memory: 4Gi, requests: {cpu: 250m, memory: 512Mi}}
  large: {cpu: "4", memory: 8Gi}
defaultSize: small
disk: 10Gi
requestTTL: 1h
maxRequestTTL: 24h
gateway: {host: hatch.example.com, port: 22}
workspaceGateway: {host: hatch-gateway.hatch.svc.cluster.local, port: 22}
runtimeClassName: kata
`

func chartTemplate(t *testing.T) []byte {
	t.Helper()
	template, err := os.ReadFile("../../charts/hatch/files/workspace.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return template
}

func chartBuild(t *testing.T) []byte {
	t.Helper()
	build, err := os.ReadFile("../../charts/hatch/files/build.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return build
}

func newConfig(t *testing.T) control.Config {
	t.Helper()
	c, err := control.ParseConfig([]byte(settings), chartTemplate(t), chartBuild(t))
	if err != nil {
		t.Fatalf("the chart's workspace template and test settings must parse: %v", err)
	}
	return c
}

func TestParseConfigRefusesSettingsTheAPICantUse(t *testing.T) {
	tests := []struct {
		name, from, to, want string
	}{
		{"no allowed images", "allowed: [ghcr.io/harville-labs/hatch/workspace, docker.io/library/debian:13]", "allowed: []", "images.allowed is empty"},
		{"default size missing", "defaultSize: small", "defaultSize: huge", `defaultSize "huge"`},
		{"zero cpu", `small: {cpu: "1", memory: 2Gi, requests: {cpu: 500m}}`, `small: {cpu: "0", memory: 2Gi}`, `size "small" needs a positive cpu`},
		{"a cpu request above the limit", "requests: {cpu: 500m}", "requests: {cpu: 1500m}", `size "small": requests.cpu 1500m is above its cpu limit 1; set requests.cpu to 1 or less`},
		{"a memory request above the limit", "requests: {cpu: 500m}", "requests: {memory: 3Gi}", `size "small": requests.memory 3Gi is above its memory limit 2Gi`},
		{"a zero request", "requests: {cpu: 500m}", "requests: {cpu: 0}", `size "small": requests.cpu must be positive`},
		{"an unknown size field", "requests: {cpu: 500m}", "request: {cpu: 500m}", `unknown field "request"`},
		{"zero disk", "disk: 10Gi", "disk: 0", "disk must be"},
		{"no request ttl", "requestTTL: 1h", "requestTTL: 0s", "requestTTL"},
		{"a max request ttl below the default", "maxRequestTTL: 24h", "maxRequestTTL: 30m", "maxRequestTTL"},
		{"no max request ttl", "maxRequestTTL: 24h\n", "", "maxRequestTTL"},
		{"no gateway host", "host: hatch.example.com", `host: ""`, "gateway needs"},
		{"unknown field", "disk: 10Gi", "disk: 10Gi\ndisks: 1", "unknown field"},
		{"no build wait", "wait: 50s", "wait: 0s", "builds.wait"},
		{"a build repository with a tag", "buildRepository: registry.example.com/hatch/built", "buildRepository: registry.example.com/hatch/built:x", "without a tag"},
		{"a build repository without a push secret", "pushSecret: hatch-push", `pushSecret: ""`, "images.pushSecret"},
		{"an operator who is no User name", "disk: 10Gi", "disk: 10Gi\noperators: [Ada]", `operators: "Ada" isn't a User name`},
		{"a CI rule that trusts every repository", "disk: 10Gi", "disk: 10Gi\nci: {rules: [{issuer: https://token.actions.githubusercontent.com, claims: {ref: refs/heads/main}, user: ada}]}", "ci.rules[0].claims must pin one of"},
		{"a build repository without a base", "buildBase: ghcr.io/harville-labs/hatch/workspace", `buildBase: ""`, "images.buildBase"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := control.ParseConfig([]byte(strings.Replace(settings, tt.from, tt.to, 1)), chartTemplate(t), chartBuild(t))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ParseConfig error = %v, want one mentioning %q", err, tt.want)
			}
		})
	}
}

func TestParseConfigRefusesATemplateWithoutTheWorkspaceParts(t *testing.T) {
	tests := []struct {
		name, from, to, want string
	}{
		{"no workspace container", "- name: workspace", "- name: other", `no container named "workspace"`},
		{"no home volume", "name: home\n      spec:", "name: data\n      spec:", `no volumeClaimTemplate named "home"`},
		{"unlabeled pod", "  podTemplate:\n    metadata:\n      labels:\n        hatch.harville.dev/workspace: \"true\"", "  podTemplate:\n    metadata:\n      labels: {}", "must be labeled"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			template := strings.Replace(string(chartTemplate(t)), tt.from, tt.to, 1)
			if template == string(chartTemplate(t)) {
				t.Fatalf("test edit %q matched nothing in the chart template", tt.from)
			}
			_, err := control.ParseConfig([]byte(settings), []byte(template), chartBuild(t))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ParseConfig error = %v, want one mentioning %q", err, tt.want)
			}
		})
	}
}

func TestExampleWorkspacesMatchTheChartTemplate(t *testing.T) {
	read := func(path string) agentsv1beta1.Sandbox {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var sb agentsv1beta1.Sandbox
		if err := yaml.UnmarshalStrict(data, &sb); err != nil {
			t.Fatal(err)
		}
		return sb
	}
	c := newConfig(t)
	for path, settings := range map[string]hatchv1alpha1.WorkspaceSettings{
		"../../examples/workspace.yaml":         {},
		"../../examples/workspace-docker.yaml":  {Docker: true},
		"../../examples/workspace-desktop.yaml": {Desktop: true},
	} {
		in := control.CreateInput{WorkspaceSettings: settings}
		example := read(path)
		in.Name, in.Image, in.Size = example.Name, "ghcr.io/harville-labs/hatch/workspace:latest", "medium"
		parsed, err := c.ParseCreate("ada", in)
		if err != nil {
			t.Fatal(err)
		}
		example.Spec.OperatingMode = agentsv1beta1.SandboxOperatingModeRunning
		if !equality.Semantic.DeepEqual(example.Spec, c.Render("ada", parsed, now).Spec) {
			t.Errorf("%s differs from a workspace the API creates for ada from charts/hatch/files/workspace.yaml with %+v; change them together", path, in)
		}
	}
}
