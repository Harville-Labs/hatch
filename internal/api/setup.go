package api

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	byAgent = "you"
	byOwner = "owner"

	computerRenewal = 7 * 24 * time.Hour
)

// Setup is get_setup's checklist of the caller's account. It holds names,
// states and counts, never a key, token, code or credential's value.
type Setup struct {
	User         string              `json:"user"`
	App          string              `json:"app,omitempty" jsonschema:"the hatch web app, where the owner does the steps only a person can; empty when this hatch serves none"`
	Logins       []SetupLogin        `json:"logins" jsonschema:"each login shared by all your workspaces: claude and the forges. Empty when this hatch doesn't share logins, so each workspace signs in on its own"`
	ModelServers ModelServerList     `json:"modelServers" jsonschema:"the OpenAI-compatible servers OpenCode uses in every workspace, without keys, and how the latest check went"`
	Credentials  []string            `json:"credentials" jsonschema:"names of the environment variables every workspace's sessions get; never their values"`
	Templates    []string            `json:"templates" jsonschema:"names of your saved workspace templates"`
	APITokens    int                 `json:"apiTokens" jsonschema:"API tokens that haven't expired; only the owner makes them, at apiTokensUrl"`
	APITokensURL string              `json:"apiTokensUrl,omitempty"`
	Computers    []SetupComputer     `json:"computers" jsonschema:"computers connect_computer gave a key"`
	SSHKeys      int                 `json:"sshKeys" jsonschema:"SSH keys the owner added by hand, besides the computers'"`
	Quota        control.QuotaReport `json:"quota"`
	Next         []SetupStep         `json:"next" jsonschema:"what is left, in order: do the steps by you, and send the owner each url of the steps by owner"`
}

// SetupLogin is one shared login: its state, and as whom and where a forge
// is linked.
type SetupLogin struct {
	Name    string `json:"name"`
	State   string `json:"state" jsonschema:"none, pending (a sign-in waits for the owner), loggedIn or failed"`
	Account string `json:"account,omitempty"`
	Host    string `json:"host,omitempty"`
}

type SetupComputer struct {
	Name      string    `json:"name"`
	ExpiresAt time.Time `json:"expiresAt"`
	Expired   bool      `json:"expired"`
}

// SetupStep is one thing left to set up. By is "you" for a step the agent
// does with Tool, or "owner" for one only a person can do, at URL.
type SetupStep struct {
	By   string `json:"by" jsonschema:"you: call tool. owner: only a person can do it; send them url"`
	Step string `json:"step"`
	Tool string `json:"tool,omitempty"`
	URL  string `json:"url,omitempty"`
}

// GetSetup reports what the caller's account has set up and what is left.
// It reads only recorded outcomes, so it never starts a sign-in or sees a
// code.
func (s *Service) GetSetup(ctx context.Context, caller workspace.Caller) (Setup, error) {
	user, err := s.Fleet.User(ctx, caller.User)
	if err != nil {
		return Setup{}, err
	}
	logins, err := s.sharedLogins(ctx, caller.User)
	if err != nil {
		return Setup{}, err
	}
	servers, err := s.ModelServers(ctx, caller.User)
	if err != nil {
		return Setup{}, err
	}
	env, err := s.EnvNames(ctx, caller.User)
	if err != nil {
		return Setup{}, err
	}
	quota, err := s.Quota(ctx, caller.User, struct{}{})
	if err != nil {
		return Setup{}, err
	}
	workspaces, err := s.List(ctx, caller.User)
	if err != nil {
		return Setup{}, err
	}
	links := s.links()
	st := Setup{
		User: string(caller.User), App: s.AppURL, Logins: logins, ModelServers: servers, Credentials: env.Names,
		Templates: []string{}, Computers: []SetupComputer{}, Quota: quota, APITokensURL: links.account(sectionTokens),
	}
	for _, t := range templateList(user).Templates {
		st.Templates = append(st.Templates, t.Name)
	}
	for _, t := range s.tokenList(sandbox.TokensOf(user)).Tokens {
		if !t.Expired {
			st.APITokens++
		}
	}
	for _, k := range s.keyList(user).Keys {
		if k.Computer == "" {
			st.SSHKeys++
			continue
		}
		st.Computers = append(st.Computers, SetupComputer{Name: k.Computer, ExpiresAt: *k.ExpiresAt, Expired: k.Expired})
	}
	st.Next = setupSteps(st, links, caller.Workspace != "", s.Config.Logins.Enabled, workspaces, s.Now())
	return st, nil
}

// sharedLogins reports each shared login from the outcome recorded on the
// caller's login claim and any login Job, without asking a login pod.
func (s *Service) sharedLogins(ctx context.Context, caller workspace.Name) ([]SetupLogin, error) {
	if !s.Config.Logins.Enabled {
		return []SetupLogin{}, nil
	}
	claim, err := s.LoginPods.Claim(ctx, control.LoginClaim(caller))
	if err != nil {
		return nil, err
	}
	out := make([]SetupLogin, 0, len(control.SharedLogins))
	for _, l := range control.SharedLogins {
		job, err := s.loginJob(ctx, caller, l)
		if err != nil {
			return nil, err
		}
		v := control.ViewLogin(l, claim, job, nil)
		out = append(out, SetupLogin{Name: v.Harness, State: v.State, Account: v.Account, Host: linkedHost(l, v)})
	}
	return out, nil
}

func linkedHost(l control.Login, v control.LoginView) string {
	if !l.IsForge() || v.State != control.LoginLoggedIn {
		return ""
	}
	return v.Host
}

// setupSteps decides what is left to set up from what st found.
func setupSteps(st Setup, links appLinks, fromWorkspace, loginsOn bool, workspaces []control.Workspace, now time.Time) []SetupStep {
	steps := []SetupStep{}
	owner := func(section, step string) {
		steps = append(steps, SetupStep{By: byOwner, Step: step, URL: links.account(section)})
	}
	agent := func(tool, step string) {
		steps = append(steps, SetupStep{By: byAgent, Tool: tool, Step: step})
	}
	linked := false
	for _, l := range st.Logins {
		switch {
		case l.Name == string(control.Claude) && l.State == control.LoginPending:
			owner(sectionLogins, "A Claude sign-in is waiting for the owner: they finish it on "+links.accountPage(sectionLogins)+".")
		case l.Name == string(control.Claude) && l.State != control.LoginLoggedIn:
			owner(sectionLogins, "Sign in to Claude once on "+links.accountPage(sectionLogins)+"; every workspace with Claude Remote Control, and every claude task, uses that login.")
		case l.State == control.LoginPending:
			owner(sectionForges, fmt.Sprintf("Linking %s is waiting for the owner: they finish it on %s.", l.Name, links.accountPage(sectionForges)))
		case l.State == control.LoginLoggedIn:
			linked = true
		}
	}
	if loginsOn && !linked && !slices.ContainsFunc(st.Logins, func(l SetupLogin) bool { return l.Name != string(control.Claude) && l.State == control.LoginPending }) {
		owner(sectionForges, "Link GitHub or GitLab on "+links.accountPage(sectionForges)+" so workspaces clone private repositories, push and open pull requests as the owner.")
	}
	steps = append(steps, modelServerSteps(st.ModelServers, links, fromWorkspace)...)
	if !fromWorkspace {
		for _, c := range st.Computers {
			if c.Expired || c.ExpiresAt.Sub(now) < computerRenewal {
				agent("connect_computer", fmt.Sprintf("The key of computer %s expires %s: if this is that computer, connect_computer again with the same name renews it.", c.Name, c.ExpiresAt.UTC().Format(time.RFC3339)))
			}
		}
		if len(st.Computers) == 0 && st.SSHKeys == 0 {
			agent("connect_computer", "No computer can reach your workspaces over SSH yet: generate a key here and call connect_computer to add this one.")
		}
	}
	for _, w := range workspaces {
		var own []string
		for _, h := range w.RemoteControl {
			if !loginsOn || !control.Harness(h).Shareable() {
				own = append(own, h)
			}
		}
		if len(own) == 0 {
			continue
		}
		steps = append(steps, SetupStep{By: byAgent, Tool: "wait_workspace", URL: links.workspace(w.Name), Step: fmt.Sprintf(
			"Workspace %s signs %s in on its own: wait_workspace on it says whether one needs a sign-in, which the owner does on %s.",
			w.Name, strings.Join(own, " and "), links.workspacePage(w.Name))})
	}
	return steps
}

// modelServerSteps fixes a failed check and picks models for a server that
// has none.
func modelServerSteps(list ModelServerList, links appLinks, fromWorkspace bool) []SetupStep {
	var steps []SetupStep
	check := list.Check
	for _, srv := range list.Servers {
		checked := check != nil && check.Server == srv.Name
		switch {
		case checked && check.State == control.CheckRunning:
			steps = append(steps, SetupStep{By: byAgent, Tool: "list_model_servers", Step: fmt.Sprintf("Model server %s is being checked: list_model_servers shows how it went.", srv.Name)})
		case checked && check.State != string(login.Reachable):
			fix := SetupStep{By: byAgent, Tool: "add_model_server", Step: checkFailed(srv.Name, check) + " Add it again with the right baseURL or apiKey, which checks it again."}
			if fromWorkspace {
				fix = SetupStep{By: byOwner, URL: links.account(sectionModelServers), Step: checkFailed(srv.Name, check) + " The owner fixes its URL or key on " + links.accountPage(sectionModelServers) + "."}
			}
			steps = append(steps, fix)
		case len(srv.Models) == 0 && checked:
			steps = append(steps, SetupStep{By: byAgent, Tool: "set_model_server_models", Step: fmt.Sprintf("Model server %s answers but OpenCode offers none of its models: pick some from the check's models with set_model_server_models.", srv.Name)})
		case len(srv.Models) == 0:
			steps = append(steps, SetupStep{By: byAgent, Tool: "check_model_server", Step: fmt.Sprintf("Model server %s has no models picked: check_model_server lists what it serves, then set_model_server_models picks them.", srv.Name)})
		}
	}
	return steps
}

func checkFailed(server string, check *control.ModelCheck) string {
	return strings.TrimSpace(fmt.Sprintf("Model server %s's check answered %s. %s", server, check.State, check.Message))
}
