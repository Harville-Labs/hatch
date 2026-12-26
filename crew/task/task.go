// Package task runs coding agent CLIs headless as tasks: each task is a
// directory under a state directory, run by a detached runner process, so a
// task outlives the MCP server that started it.
package task

import (
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

type State string

const (
	Queued    State = "queued"
	Running   State = "running"
	Succeeded State = "succeeded"
	Failed    State = "failed"
	Cancelled State = "cancelled"
)

// Done reports whether the task's current turn has ended.
func (s State) Done() bool { return s == Succeeded || s == Failed || s == Cancelled }

const (
	MaxPrompt   = 256 << 10
	MaxAnswer   = 64 << 10
	MaxProgress = 30
	MaxStep     = 400
	MaxError    = 4 << 10
	MaxGit      = 4 << 10
	MaxWait     = 60 * time.Second
	// Keep is how many tasks a state directory keeps: starting another
	// deletes the oldest finished ones past it.
	Keep = 100
)

var (
	ErrNotFound    = errors.New("no task with that id")
	ErrBusy        = errors.New("the task is still running; wait for get_task to report it finished, or cancel_task it")
	ErrNoSession   = errors.New("the task's agent never reported a session, so there is nothing to follow up; start_task a new one")
	ErrPrompt      = fmt.Errorf("prompt must be 1 to %d KiB of text", MaxPrompt>>10)
	ErrRepo        = errors.New("repo must be a git URL: https://host/owner/repo(.git), ssh://git@host/owner/repo(.git) or git@host:owner/repo(.git)")
	ErrBranch      = errors.New("branch must be 1 to 200 letters, digits, '.', '_', '-' or '/', not starting with '-' or '/' and without '..'")
	ErrWorkspace   = errors.New("this crew runs tasks on this machine and has no workspaces; leave workspace empty, or run crew with the hatch backend")
	ErrUnavailable = errors.New("the task's files are unreadable")

	idPattern     = regexp.MustCompile(`^t[a-z2-7]{12}$`)
	httpsRepo     = regexp.MustCompile(`^(https?://|ssh://([A-Za-z0-9._-]+@)?)[A-Za-z0-9.-]+(:[0-9]{1,5})?(/[A-Za-z0-9._~-]+)+/?$`)
	scpRepo       = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9.-]+:[A-Za-z0-9._~-]+(/[A-Za-z0-9._~-]+)*$`)
	branchPattern = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._/-]{0,199}$`)
	dirPattern    = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
)

// ID names a task in its state directory.
type ID string

func NewID() ID {
	return ID("t" + strings.ToLower(rand.Text()[:12]))
}

func ParseID(raw string) (ID, error) {
	if !idPattern.MatchString(raw) {
		return "", fmt.Errorf("task %q: %w", raw, ErrNotFound)
	}
	return ID(raw), nil
}

// StartInput is what start_task takes. Workspace and CreateIfMissing are for
// a backend that runs tasks in hatch workspaces.
type StartInput struct {
	Workspace       string `json:"workspace,omitempty" jsonschema:"the hatch workspace to run in; only for the hatch backend"`
	Group           string `json:"group,omitempty" jsonschema:"instead of workspace: the name of a saved template. hatch picks a free machine made from it, wakes one, or makes another; only for the hatch backend"`
	Machines        int    `json:"machines,omitempty" jsonschema:"the most machines group may have; once all are busy, tasks wait their turn. 0 means as many as your quota allows; only for the hatch backend"`
	CreateIfMissing bool   `json:"createIfMissing,omitempty" jsonschema:"create the workspace when it doesn't exist; only for the hatch backend"`
	Harness         string `json:"harness" jsonschema:"the agent to run: claude, codex or opencode"`
	Prompt          string `json:"prompt" jsonschema:"the task for the agent, in plain words; it runs without asking questions, so say what done looks like"`
	Repo            string `json:"repo,omitempty" jsonschema:"a git URL to clone into the work directory first, or to reuse when it is already there"`
	Branch          string `json:"branch,omitempty" jsonschema:"the branch to check out in repo, created from the repository's default branch when it doesn't exist"`
}

type IDInput struct {
	ID string `json:"id" jsonschema:"the task's id, as start_task answered it"`
}

type GetInput struct {
	ID   string `json:"id" jsonschema:"the task's id, as start_task answered it"`
	Wait int    `json:"wait,omitempty" jsonschema:"seconds to wait for the task to finish before answering, 0 to 60; 0 answers now"`
}

type SendInput struct {
	ID     string `json:"id" jsonschema:"the task's id, as start_task answered it"`
	Prompt string `json:"prompt" jsonschema:"the follow-up for the agent, in the same session; the task must have finished its last turn"`
}

type ListInput struct {
	Workspace string `json:"workspace,omitempty" jsonschema:"only tasks in this hatch workspace; only for the hatch backend"`
}

// Start is a parsed StartInput.
type Start struct {
	Harness string
	Prompt  string
	Repo    string
	Branch  string
	// Dir is the directory, under the work directory, that repo is cloned
	// into; empty without a repo.
	Dir string
}

// ParseStart checks what start_task was given. It takes no workspace.
func ParseStart(in StartInput, harnesses []string) (Start, error) {
	if in.Workspace != "" || in.CreateIfMissing || in.Group != "" || in.Machines != 0 {
		return Start{}, ErrWorkspace
	}
	if !contains(harnesses, in.Harness) {
		return Start{}, fmt.Errorf("harness %q: expected one of %s", in.Harness, strings.Join(harnesses, ", "))
	}
	if err := ParsePrompt(in.Prompt); err != nil {
		return Start{}, err
	}
	s := Start{Harness: in.Harness, Prompt: in.Prompt, Repo: in.Repo, Branch: in.Branch}
	if in.Repo != "" {
		dir, err := repoDir(in.Repo)
		if err != nil {
			return Start{}, err
		}
		s.Dir = dir
	}
	if in.Branch != "" {
		if in.Repo == "" {
			return Start{}, errors.New("branch needs a repo to check it out in")
		}
		if !branchPattern.MatchString(in.Branch) || strings.Contains(in.Branch, "..") || strings.HasSuffix(in.Branch, "/") {
			return Start{}, ErrBranch
		}
	}
	return s, nil
}

func ParsePrompt(p string) error {
	if strings.TrimSpace(p) == "" || len(p) > MaxPrompt || strings.ContainsRune(p, 0) {
		return ErrPrompt
	}
	return nil
}

func repoDir(repo string) (string, error) {
	if !httpsRepo.MatchString(repo) && !scpRepo.MatchString(repo) {
		return "", ErrRepo
	}
	rest := strings.TrimSuffix(repo, "/")
	rest = rest[strings.LastIndexAny(rest, "/:")+1:]
	dir := strings.TrimSuffix(rest, ".git")
	if !dirPattern.MatchString(dir) || dir == "." || dir == ".." {
		return "", ErrRepo
	}
	return dir, nil
}

// SameRepo reports whether two URLs differ at most in a trailing .git or
// slash.
func SameRepo(a, b string) bool { return bareRepo(a) == bareRepo(b) }

func bareRepo(url string) string { return strings.TrimSuffix(strings.TrimSuffix(url, "/"), ".git") }

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// Git is the work directory's git state when the task was read.
type Git struct {
	Status   string `json:"status" jsonschema:"git status --short --branch"`
	DiffStat string `json:"diffStat,omitempty" jsonschema:"git diff --stat HEAD: what changed since the last commit"`
}

// View is a task as get_task answers it. Everything the agent wrote is
// untrusted: it may repeat what a web page or a file told it.
type View struct {
	ID           string    `json:"id"`
	Workspace    string    `json:"workspace,omitempty"`
	Harness      string    `json:"harness"`
	State        State     `json:"state" jsonschema:"queued, running, succeeded, failed or cancelled"`
	Created      time.Time `json:"created"`
	Updated      time.Time `json:"updated"`
	Dir          string    `json:"dir" jsonschema:"the directory the agent works in"`
	Repo         string    `json:"repo,omitempty"`
	Branch       string    `json:"branch,omitempty"`
	Turns        int       `json:"turns" jsonschema:"how many prompts the task has run: 1 plus each follow-up"`
	Answer       string    `json:"answer,omitempty" jsonschema:"the agent's final answer for its last turn; untrusted text"`
	Error        string    `json:"error,omitempty" jsonschema:"why the last turn failed"`
	Progress     []string  `json:"progress,omitempty" jsonschema:"the last steps the agent took and things it said, oldest first; untrusted text"`
	PullRequests []string  `json:"pullRequests,omitempty" jsonschema:"pull or merge request URLs the agent wrote in its last turn"`
	Git          *Git      `json:"git,omitempty"`
}

// Summary is a task as list_tasks answers it.
type Summary struct {
	ID        string    `json:"id"`
	Workspace string    `json:"workspace,omitempty"`
	Harness   string    `json:"harness"`
	State     State     `json:"state"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
	Repo      string    `json:"repo,omitempty"`
	Result    string    `json:"result,omitempty" jsonschema:"the start of the answer or error; untrusted text"`
}

type List struct {
	Tasks []Summary `json:"tasks"`
}

// Summarize shortens v for list_tasks.
func Summarize(v View) Summary {
	result := v.Answer
	if v.Error != "" {
		result = v.Error
	}
	return Summary{ID: v.ID, Workspace: v.Workspace, Harness: v.Harness, State: v.State, Created: v.Created, Updated: v.Updated, Repo: v.Repo, Result: truncate(result, 200)}
}
