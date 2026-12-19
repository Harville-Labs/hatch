package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func bareMachine(t *testing.T) environment {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	home := t.TempDir()
	return environment{Home: home, StateDir: filepath.Join(home, "state"), WorkDir: filepath.Join(home, "work"), ConfigDir: filepath.Join(home, "config")}
}

func doctorJSON(t *testing.T, env environment) doctorReport {
	t.Helper()
	var out bytes.Buffer
	if err := runDoctor(context.Background(), env, []string{"--json"}, &out); err != nil {
		t.Fatal(err)
	}
	var r doctorReport
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatalf("doctor --json printed %q: %v", out.String(), err)
	}
	return r
}

func TestDoctorJSONSaysHowToInstallEachMissingAgent(t *testing.T) {
	r := doctorJSON(t, bareMachine(t))
	if r.Ready || r.Backend.Kind != "local" || len(r.Agents) != 3 {
		t.Fatalf("doctor --json = %+v; want three agents, the local backend, not ready", r)
	}
	for _, a := range r.Agents {
		if a.Installed || !strings.HasPrefix(a.Fix, "curl -fsSL https://") {
			t.Errorf("%s = %+v; want not installed, with its install command", a.Name, a)
		}
	}
}

func TestDoctorJSONSendsTheOwnerToTheTokensCardWhenNoTokenIsStored(t *testing.T) {
	env := bareMachine(t)
	var out bytes.Buffer
	if err := runHatch(env, []string{"url", "https://hatch.example.com"}, os.Stdin, &out); err != nil {
		t.Fatal(err)
	}
	r := doctorJSON(t, env)
	if r.Ready || r.Backend.Kind != "hatch" || r.Backend.Token != tokenMissing || !strings.Contains(r.Backend.Fix, "https://hatch.example.com/account#tokens") {
		t.Fatalf("doctor --json backend = %+v; want a missing token and the page that makes one", r.Backend)
	}
}

func TestMCPConfigRunsThisCrewOverStdio(t *testing.T) {
	var out bytes.Buffer
	if err := runMCPConfig(&out); err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(out.Bytes(), &cfg); err != nil {
		t.Fatalf("mcp-config printed %q: %v", out.String(), err)
	}
	self, _ := os.Executable()
	crew := cfg.MCPServers["crew"]
	if crew.Command != self || strings.Join(crew.Args, " ") != "mcp" {
		t.Fatalf("mcp-config = %s; want %s mcp", out.String(), self)
	}
}
