package api_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/Harville-Labs/hatch/internal/api"
)

func publicLine(t *testing.T) string {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))) + " laptop"
}

func TestCreateNeedsOnlyRemoteControlAndPicksTheNameAndImage(t *testing.T) {
	h := newHarness(t)
	w := mustCall(t, h.connect(t, "ada"), "create_workspace", map[string]any{"remoteControl": []string{"claude"}})
	if name, _ := w["name"].(string); !regexp.MustCompile(`^ws-[a-z2-7]{6}$`).MatchString(name) {
		t.Errorf("generated name = %q", name)
	}
	if w["image"] != h.cfg.TemplateImage() || h.cfg.TemplateImage() == "" {
		t.Errorf("image = %v; want the chart's workspace image %q", w["image"], h.cfg.TemplateImage())
	}
}

func TestConnectComputerGivesThisComputerAKeyAndTheSSHConfigOfEveryWorkspace(t *testing.T) {
	h := newHarness(t)
	ada := h.connect(t, "ada")
	for _, name := range []string{"dev", "lab"} {
		mustCall(t, ada, "create_workspace", map[string]any{"name": name})
	}
	before := time.Now()
	got := mustCall(t, ada, "connect_computer", map[string]any{"computer": "laptop", "publicKey": publicLine(t), "identityFile": "~/.ssh/hatch_laptop"})
	config, _ := got["sshConfig"].(string)
	for _, host := range []string{"dev", "lab"} {
		if !strings.Contains(config, "Host "+host+"\n") {
			t.Errorf("sshConfig has no Host %s:\n%s", host, config)
		}
	}
	if strings.Count(config, "IdentityFile ~/.ssh/hatch_laptop\n") != 2 || strings.Count(config, "IdentitiesOnly yes") != 2 {
		t.Errorf("sshConfig doesn't point both hosts at the computer's key:\n%s", config)
	}
	apps := toJSON(t, got["desktopApps"])
	for _, want := range []string{
		`{"id":"hatch-dev","name":"hatch: dev","sshHost":"dev"}`,
		`{"projects":[{"label":"hatch: lab","remotePath":"/home/hatch"}],"sshAlias":"lab"}`,
	} {
		if !strings.Contains(apps, want) {
			t.Errorf("desktopApps lacks %s:\n%s", want, apps)
		}
	}
	expires, err := time.Parse(time.RFC3339, got["expiresAt"].(string))
	if err != nil || expires.Before(before.Add(30*24*time.Hour-time.Minute)) || expires.After(time.Now().Add(30*24*time.Hour)) {
		t.Errorf("expiresAt = %v, %v; want 30 days from now", got["expiresAt"], err)
	}
	keys, err := h.service.Keys(context.Background(), "ada")
	if err != nil {
		t.Fatal(err)
	}
	var laptop *api.Key
	for i, k := range keys.Keys {
		if k.Computer == "laptop" {
			laptop = &keys.Keys[i]
		}
	}
	if laptop == nil || laptop.Origin != "test" || laptop.Expired {
		t.Fatalf("the Account page's keys = %+v; want the laptop, connected by the MCP client named test", keys.Keys)
	}
	mustCall(t, ada, "disconnect_computer", map[string]any{"computer": "laptop"})
	keys, _ = h.service.Keys(context.Background(), "ada")
	for _, k := range keys.Keys {
		if k.Computer == "laptop" {
			t.Fatal("disconnect_computer left the laptop's key")
		}
	}
}

func TestConnectComputerRefusesAPathThatIsntAKeyFile(t *testing.T) {
	ada := newHarness(t).connect(t, "ada")
	for _, path := range []string{"", "id_ed25519", "~/.ssh/key\nHost *", "~/.ssh/my key"} {
		if _, errText := call(t, ada, "connect_computer", map[string]any{"computer": "laptop", "publicKey": publicLine(t), "identityFile": path}); !strings.Contains(errText, "identityFile must be") {
			t.Errorf("identityFile %q: %q", path, errText)
		}
	}
}

func TestAWorkspaceSessionConnectsComputersOnlyWhenTheChartAllowsIt(t *testing.T) {
	h := newHarness(t)
	mustCall(t, h.connect(t, "ada"), "create_workspace", map[string]any{"name": "dev"})
	fromDev := h.connect(t, "ada/dev")
	args := map[string]any{"computer": "box", "publicKey": publicLine(t), "identityFile": "~/.ssh/hatch_box"}
	if _, errText := call(t, fromDev, "connect_computer", args); !strings.Contains(errText, "inside a workspace can't connect") {
		t.Fatalf("connect_computer from a workspace: %q", errText)
	}
	if _, errText := call(t, fromDev, "disconnect_computer", map[string]any{"computer": "box"}); !strings.Contains(errText, "inside a workspace can't connect") {
		t.Fatalf("disconnect_computer from a workspace: %q", errText)
	}
	h.service.Config.ComputersFromWorkspaces = true
	mustCall(t, fromDev, "connect_computer", args)
	keys, _ := h.service.Keys(context.Background(), "ada")
	for _, k := range keys.Keys {
		if k.Computer == "box" && !strings.Contains(k.Origin, "from workspace dev") {
			t.Errorf("origin = %q; want it to name the workspace that connected it", k.Origin)
		}
	}
}

func TestTheKeyListShowsWhenEachKeyLastLoggedIn(t *testing.T) {
	used, unused := publicLine(t), publicLine(t)
	fingerprint := func(line string) string {
		key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil {
			t.Fatal(err)
		}
		return ssh.FingerprintSHA256(key)
	}
	ada := newUser("ada", 2, "4")
	if err := unstructured.SetNestedStringSlice(ada.Object, []string{used, unused}, "spec", "sshKeys"); err != nil {
		t.Fatal(err)
	}
	if err := unstructured.SetNestedField(ada.Object, map[string]any{fingerprint(used): "2026-12-13T11:00:00Z"}, "status", "keysLastUsed"); err != nil {
		t.Fatal(err)
	}
	service, _, _ := newService(t, ada)
	keys, err := service.Keys(context.Background(), "ada")
	if err != nil {
		t.Fatal(err)
	}
	last := map[string]*time.Time{}
	for _, k := range keys.Keys {
		last[k.Fingerprint] = k.LastUsedAt
	}
	if got := last[fingerprint(used)]; got == nil || !got.Equal(time.Date(2026, 12, 13, 11, 0, 0, 0, time.UTC)) {
		t.Errorf("lastUsedAt of the key that logged in = %v, want 2026-12-13T11:00:00Z", got)
	}
	if got := last[fingerprint(unused)]; got != nil {
		t.Errorf("lastUsedAt of a key that never logged in = %v, want none", got)
	}
}
