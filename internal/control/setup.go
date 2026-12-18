package control

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	corev1 "k8s.io/api/core/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
)

// A workspace made with a repo or a setup command prepares itself each time
// it starts: hatch-setup in the workspace image clones the repo into
// ~/work/<dir> unless that clone exists, then runs the command there unless
// it already succeeded. The container's environment carries them, and the
// idler records the state hatch-setup reports in idle.SetupStatusAnnotation.
const (
	RepoEnv    = "HATCH_REPO"
	BranchEnv  = "HATCH_BRANCH"
	RepoDirEnv = "HATCH_REPO_DIR"
	SetupEnv   = "HATCH_SETUP"

	MaxRepo  = 2048
	MaxSetup = 4096
)

// Setup is what a workspace prepares on its first start. Dir is the folder
// under ~/work the clone goes to, named after the repository.
type Setup struct {
	Repo    string
	Branch  string
	Dir     string
	Command string
}

var (
	ErrRepo              = fmt.Errorf("repo must be an https://, http:// or ssh:// URL, or user@host:path, of at most %d characters with no spaces, such as https://github.com/org/app.git", MaxRepo)
	ErrRepoCredentials   = errors.New("repo must not carry a user, password or token: it would be saved in plain text. Link GitHub or GitLab on the Account page of the hatch web app, and hatch clones private repositories as that account")
	ErrRepoName          = errors.New("repo must end in a repository name of letters, digits, '.', '_' or '-' that doesn't start with '.', such as app.git")
	ErrBranch            = errors.New("branch must be a git branch name of at most 255 letters, digits, '.', '_', '-' and '/', not starting with '-', '.' or '/', without '..' or '//', and not ending in '/', '.' or .lock")
	ErrBranchWithoutRepo = errors.New("branch needs a repo to check out")
	ErrSetup             = fmt.Errorf("setup must be a shell command of at most %d bytes with no NUL byte", MaxSetup)

	scpRepo  = regexp.MustCompile(`^(?:[A-Za-z0-9._-]+@)?[A-Za-z0-9.-]+:[A-Za-z0-9._~/-]+$`)
	repoName = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]{0,99}$`)
	branch   = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._/-]{0,254}$`)
)

// ParseSetup checks a workspace's repo, branch and setup command. All three
// are optional; a branch needs a repo.
func ParseSetup(repo, branchName, command string) (Setup, error) {
	s := Setup{Repo: repo, Branch: branchName, Command: command}
	if repo != "" {
		dir, err := parseRepo(repo)
		if err != nil {
			return Setup{}, err
		}
		s.Dir = dir
	}
	if branchName != "" {
		if repo == "" {
			return Setup{}, ErrBranchWithoutRepo
		}
		if !validBranch(branchName) {
			return Setup{}, fmt.Errorf("%q: %w", branchName, ErrBranch)
		}
	}
	if len(command) > MaxSetup || strings.ContainsRune(command, 0) {
		return Setup{}, ErrSetup
	}
	return s, nil
}

// parseRepo accepts the URLs git clones over a network with the workspace's
// own credentials, and returns the folder the clone goes to.
func parseRepo(repo string) (string, error) {
	if len(repo) > MaxRepo || strings.HasPrefix(repo, "-") || strings.IndexFunc(repo, func(r rune) bool { return r <= ' ' || r == 0x7f }) >= 0 {
		return "", fmt.Errorf("%q: %w", repo, ErrRepo)
	}
	var p string
	switch {
	case !strings.Contains(repo, "://") && scpRepo.MatchString(repo):
		_, p, _ = strings.Cut(repo, ":")
	default:
		u, err := url.Parse(repo)
		if err != nil || u.Host == "" || u.Opaque != "" || u.RawQuery != "" || u.Fragment != "" || !slices.Contains([]string{"https", "http", "ssh"}, u.Scheme) {
			return "", fmt.Errorf("%q: %w", repo, ErrRepo)
		}
		if _, hasPassword := u.User.Password(); u.User != nil && (u.Scheme != "ssh" || hasPassword) {
			return "", ErrRepoCredentials
		}
		p = u.Path
	}
	name := strings.TrimSuffix(path.Base(strings.TrimRight(p, "/")), ".git")
	if !repoName.MatchString(name) {
		return "", fmt.Errorf("%q: %w", repo, ErrRepoName)
	}
	return name, nil
}

func validBranch(name string) bool {
	return branch.MatchString(name) && !strings.Contains(name, "..") && !strings.Contains(name, "//") &&
		!strings.HasSuffix(name, "/") && !strings.HasSuffix(name, ".") && !strings.HasSuffix(name, ".lock")
}

func (s Setup) env() []corev1.EnvVar {
	var env []corev1.EnvVar
	for _, e := range []corev1.EnvVar{
		{Name: RepoEnv, Value: s.Repo},
		{Name: BranchEnv, Value: s.Branch},
		{Name: RepoDirEnv, Value: s.Dir},
		{Name: SetupEnv, Value: s.Command},
	} {
		if e.Value != "" {
			env = append(env, e)
		}
	}
	return env
}

func withSetup(sb *agentsv1beta1.Sandbox, s Setup) {
	for i := range sb.Spec.PodTemplate.Spec.Containers {
		if ct := &sb.Spec.PodTemplate.Spec.Containers[i]; ct.Name == Container {
			ct.Env = append(ct.Env, s.env()...)
		}
	}
}

// SetupOf reads what sb prepares on its first start from its workspace
// container's environment.
func SetupOf(sb *agentsv1beta1.Sandbox) Setup {
	var s Setup
	for _, ct := range sb.Spec.PodTemplate.Spec.Containers {
		if ct.Name != Container {
			continue
		}
		for _, e := range ct.Env {
			switch e.Name {
			case RepoEnv:
				s.Repo = e.Value
			case BranchEnv:
				s.Branch = e.Value
			case RepoDirEnv:
				s.Dir = e.Value
			case SetupEnv:
				s.Command = e.Value
			}
		}
	}
	return s
}

// Prepares reports whether the workspace has anything to prepare.
func (s Setup) Prepares() bool {
	return s.Repo != "" || s.Command != ""
}
