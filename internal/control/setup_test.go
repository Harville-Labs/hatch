package control_test

import (
	"errors"
	"testing"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/idle"
)

func TestParseSetupNamesTheCloneAfterTheRepository(t *testing.T) {
	for repo, dir := range map[string]string{
		"https://github.com/org/app.git":            "app",
		"https://gitlab.example.com/group/sub/tool": "tool",
		"https://github.com/org/app/":               "app",
		"ssh://git@github.com/org/my_app.git":       "my_app",
		"git@github.com:org/app.git":                "app",
		"http://git.lan:3000/me/dot.files.git":      "dot.files",
	} {
		s, err := control.ParseSetup(repo, "", "")
		if err != nil || s.Dir != dir {
			t.Errorf("ParseSetup(%q) = %+v, %v; want dir %s", repo, s, err, dir)
		}
	}
}

func TestParseSetupRefusesWhatGitWouldMisreadOrLeak(t *testing.T) {
	tests := []struct {
		name, repo, branch, setup string
		want                      error
	}{
		{"a local path", "/srv/app.git", "", "", control.ErrRepo},
		{"a file URL", "file:///srv/app.git", "", "", control.ErrRepo},
		{"git's ext transport", "ext::sh -c touch% /tmp/pwned", "", "", control.ErrRepo},
		{"an option", "--upload-pack=touch /tmp/pwned", "", "", control.ErrRepo},
		{"a space", "https://github.com/org/my app", "", "", control.ErrRepo},
		{"a token in the URL", "https://x-access-token:ghp_secret@github.com/org/app.git", "", "", control.ErrRepoCredentials},
		{"a user in an https URL", "https://ghp_secret@github.com/org/app.git", "", "", control.ErrRepoCredentials},
		{"a password in an ssh URL", "ssh://git:hunter2@github.com/org/app.git", "", "", control.ErrRepoCredentials},
		{"no repository name", "https://github.com/", "", "", control.ErrRepoName},
		{"a hidden folder", "https://github.com/org/.git", "", "", control.ErrRepoName},
		{"a branch without a repo", "", "main", "", control.ErrBranchWithoutRepo},
		{"a branch that is an option", "https://github.com/org/app", "-b", "", control.ErrBranch},
		{"a branch with ..", "https://github.com/org/app", "a..b", "", control.ErrBranch},
		{"a branch ending in .lock", "https://github.com/org/app", "main.lock", "", control.ErrBranch},
		{"a NUL in setup", "", "", "make\x00", control.ErrSetup},
		{"a setup past the limit", "", "", string(make([]byte, control.MaxSetup+1)), control.ErrSetup},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := control.ParseSetup(tt.repo, tt.branch, tt.setup); !errors.Is(err, tt.want) {
				t.Fatalf("ParseSetup = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestAWorkspaceCarriesItsSetupAndShowsItsStatus(t *testing.T) {
	c := newConfig(t)
	sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{
		Repo: "https://github.com/org/app.git", Branch: "release/1.2", Setup: "npm ci",
	}})
	want := control.Setup{Repo: "https://github.com/org/app.git", Branch: "release/1.2", Dir: "app", Command: "npm ci"}
	if got := control.SetupOf(sb); got != want {
		t.Fatalf("SetupOf = %+v, want %+v", got, want)
	}
	sb.Annotations = map[string]string{idle.SetupStatusAnnotation: "clone-failed"}
	w := c.View(sb)
	if w.Repo != want.Repo || w.Branch != want.Branch || w.RepoDir != "app" || w.Setup != "npm ci" || w.SetupStatus != "clone-failed" {
		t.Errorf("view = %+v", w)
	}
	sb.Annotations[idle.SetupStatusAnnotation] = "pwned"
	if got := c.View(sb).SetupStatus; got != "" {
		t.Errorf("an unknown setup status shows as %q", got)
	}

	plain := create(t, c, control.CreateInput{Name: "dev"})
	if control.SetupOf(plain).Prepares() || c.View(plain).Repo != "" {
		t.Errorf("a workspace without repo or setup prepares %+v", control.SetupOf(plain))
	}
	for _, e := range workspaceContainer(t, plain).Env {
		if e.Name == control.RepoEnv || e.Name == control.SetupEnv {
			t.Errorf("a workspace without repo or setup has %s", e.Name)
		}
	}
}

func TestAnUpdateKeepsTheSetup(t *testing.T) {
	c := newConfig(t)
	sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Repo: "https://github.com/org/app.git"}})
	size, err := c.ParseUpdate("ada", control.UpdateInput{Name: "dev", Size: "large", Image: "ghcr.io/harville-labs/hatch/workspace:v2"})
	if err != nil {
		t.Fatal(err)
	}
	if got := control.SetupOf(c.Apply(sb, size, now)); got.Repo != "https://github.com/org/app.git" {
		t.Errorf("after an update the setup is %+v", got)
	}
}
