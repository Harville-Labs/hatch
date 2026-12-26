package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/crew/task"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const v1Prefix = "/api/v1"

var errAppGone = errors.New("this app isn't connected to hatch any more; connect it again")

type v1Caller struct {
	user workspace.Name
	app  *workspace.APIToken
}

type v1Query struct {
	name, description string
	required          bool
}

type v1Route struct {
	id, method, path string
	scope            workspace.Scope
	status           int
	summary          string
	query            []v1Query
	in, out          reflect.Type
	serve            func(s *webServer, w http.ResponseWriter, r *http.Request, caller v1Caller)
}

type noBody struct{}

func route[In, Out any](id, pattern string, scope workspace.Scope, status int, summary string, run func(*Service, *http.Request, v1Caller, In) (Out, error), query ...v1Query) v1Route {
	method, path, _ := strings.Cut(pattern, " ")
	return v1Route{
		id: id, method: method, path: path, scope: scope, status: status, summary: summary, query: query,
		in: reflect.TypeFor[In](), out: reflect.TypeFor[Out](),
		serve: func(s *webServer, w http.ResponseWriter, r *http.Request, caller v1Caller) {
			var in In
			if err := decode(r, &in); err != nil && !errors.Is(err, io.EOF) {
				writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("the body doesn't match %s/openapi.json: %v", v1Prefix, err))
				return
			}
			out, err := run(s.service, r, caller, in)
			s.respond(w, status, out, err)
		},
	}
}

func named(run func(*Service, context.Context, workspace.Name, control.NameInput) (control.Workspace, error)) func(*Service, *http.Request, v1Caller, noBody) (control.Workspace, error) {
	return func(s *Service, r *http.Request, c v1Caller, _ noBody) (control.Workspace, error) {
		return run(s, r.Context(), c.user, control.NameInput{Name: r.PathValue("name")})
	}
}

// V1Account is who a token acts as and what they may use.
type V1Account struct {
	User    string              `json:"user"`
	App     *V1App              `json:"app,omitempty" jsonschema:"the connected app whose token this is; absent for the user's own token"`
	Quota   control.QuotaReport `json:"quota"`
	Options control.FormOptions `json:"options" jsonschema:"what POST /workspaces accepts"`
	SSH     V1SSH               `json:"ssh" jsonschema:"where every workspace answers SSH; the SSH user is the workspace's name"`
}

type V1SSH struct {
	control.Gateway

	HostKey string `json:"hostKey" jsonschema:"the public host key every workspace answers with, as a known_hosts line has it after the host: its type, a space, and the key in base64"`
}

type V1App struct {
	Name      string            `json:"name"`
	Scopes    []workspace.Scope `json:"scopes"`
	ExpiresAt time.Time         `json:"expiresAt" jsonschema:"when the app has to be connected again"`
}

type V1Computer struct {
	Computer     string `json:"computer" jsonschema:"a name for the computer the app runs on; connecting the same name again replaces its key"`
	PublicKey    string `json:"publicKey" jsonschema:"the public key the app generated on this computer: the one line of its .pub file. Never send the private key"`
	IdentityFile string `json:"identityFile,omitempty" jsonschema:"where the private key is on this computer, such as ~/.ssh/hatch_scuttle; set it to get sshConfig, whose entries point at it"`
}

type V1Connected struct {
	Computer  string    `json:"computer"`
	ExpiresAt time.Time `json:"expiresAt" jsonschema:"when the key stops working"`
	SSHConfig string    `json:"sshConfig,omitempty" jsonschema:"with identityFile: a ~/.ssh/config entry for each workspace the user has now"`
	Hosts     []string  `json:"hosts" jsonschema:"the workspaces the key logs in to now, by the name that is both their SSH user and their Host in sshConfig"`
}

type V1Disconnected struct {
	Disconnected string `json:"disconnected" jsonschema:"the app that was disconnected"`
}

type V1Task struct {
	Harness string `json:"harness" jsonschema:"the agent to run: claude, codex or opencode"`
	Prompt  string `json:"prompt" jsonschema:"the task for the agent, in plain words; it runs without asking questions"`
	Repo    string `json:"repo,omitempty" jsonschema:"a git URL to clone first, or to reuse when it is already there"`
	Branch  string `json:"branch,omitempty" jsonschema:"the branch to check out in repo, created when it doesn't exist"`
}

// V1Waited is Waited without the sign-ins hatch is running, whose codes and
// accounts are the user's alone.
type V1Waited struct {
	Workspace     control.Workspace `json:"workspace"`
	Ready         bool              `json:"ready" jsonschema:"the workspace runs, its repo and setup command are done, and every Remote Control harness is connected"`
	Blocked       bool              `json:"blocked,omitempty" jsonschema:"waiting longer won't make it ready: show the user next, which says what they have to do"`
	RemoteControl []V1RemoteControl `json:"remoteControl,omitempty"`
	Next          string            `json:"next" jsonschema:"what the workspace waits for or what the user does now, to show to them"`
}

// V1Started is a new workspace, and with wait, whether it is ready.
type V1Started struct {
	control.Workspace

	Ready   bool   `json:"ready,omitempty" jsonschema:"with wait: the workspace runs, its repo and setup command are done, and every Remote Control harness is connected"`
	Blocked bool   `json:"blocked,omitempty" jsonschema:"with wait: waiting longer won't make it ready: show the user next, which says what they have to do"`
	Next    string `json:"next,omitempty" jsonschema:"what the workspace waits for or what the user does now, to show to them"`
}

type V1RemoteControl struct {
	Harness           string         `json:"harness"`
	SignedIn          login.SignedIn `json:"signedIn" jsonschema:"whether the workspace holds the harness's login"`
	RemoteControl     string         `json:"remoteControl,omitempty" jsonschema:"installing, install-failed, waiting-login, starting, connected or failed"`
	RemoteControlURL  string         `json:"remoteControlUrl,omitempty" jsonschema:"the link to its environment"`
	RemoteControlName string         `json:"remoteControlName,omitempty" jsonschema:"the name its app shows"`
	App               string         `json:"app,omitempty" jsonschema:"where to open it"`
}

func v1Waited(w Waited) V1Waited {
	out := V1Waited{Workspace: w.Workspace, Ready: w.Ready, Blocked: w.blocked, Next: v1Next(w)}
	for _, r := range w.RemoteControl {
		out.RemoteControl = append(out.RemoteControl, V1RemoteControl{
			Harness: r.Harness, SignedIn: r.SignedIn, RemoteControl: r.RemoteControl,
			RemoteControlURL: r.RemoteControlURL, RemoteControlName: r.RemoteControlName, App: r.App,
		})
	}
	return out
}

func v1Next(w Waited) string {
	switch {
	case w.Ready && len(w.RemoteControl) == 0:
		return "connect over SSH: " + w.Workspace.SSH
	case w.Ready:
		return "it is ready: its Remote Control is connected, so its apps show it"
	case w.Workspace.State == control.StateSuspended:
		return "it is asleep: wake it, or log in over SSH"
	case w.Workspace.State == control.StateExpired:
		return "its time limit ended: give it a new one to start it again"
	case w.blocked && w.Workspace.SetupStatus == "clone-failed":
		return fmt.Sprintf("cloning %s failed: if it is private, link GitHub or GitLab on hatch's Account page, then put the workspace to sleep and wake it to try again", w.Workspace.Repo)
	}
	return w.reason
}

func (s *Service) v1Create(r *http.Request, c v1Caller, in control.CreateInput) (V1Started, error) {
	view, err := s.Create(r.Context(), c.user, in)
	if err != nil || !in.Wait {
		return V1Started{Workspace: view}, err
	}
	waited, err := s.Wait(r.Context(), c.user, WaitInput{Name: view.Name, Timeout: startWait.String()})
	if err != nil {
		return V1Started{Workspace: view, Next: "it is starting"}, nil
	}
	return V1Started{Workspace: waited.Workspace, Ready: waited.Ready, Blocked: waited.blocked, Next: v1Next(waited)}, nil
}

type V1Message struct {
	Prompt string `json:"prompt" jsonschema:"the follow-up for the agent; the task must have finished its last turn"`
}

var v1Routes = []v1Route{
	route("getAccount", "GET /account", workspace.ScopeRead, http.StatusOK, "Who the token acts as, their quota, and what a workspace can be made with", (*Service).v1Account),
	route("disconnectApp", "DELETE /app", "", http.StatusOK, "Disconnect this app: its token and the SSH keys it registered stop working", (*Service).v1Disconnect),
	route("listWorkspaces", "GET /workspaces", workspace.ScopeRead, http.StatusOK, "List workspaces",
		func(s *Service, r *http.Request, c v1Caller, _ noBody) (WorkspaceList, error) {
			views, err := s.List(r.Context(), c.user)
			return WorkspaceList{Workspaces: views}, err
		}),
	route("createWorkspace", "POST /workspaces", workspace.ScopeWorkspaces, http.StatusCreated, "Create a workspace; with wait, answer once it is ready", (*Service).v1Create),
	route("getWorkspace", "GET /workspaces/{name}", workspace.ScopeRead, http.StatusOK, "Get a workspace", named((*Service).Get)),
	route("updateWorkspace", "PATCH /workspaces/{name}", workspace.ScopeWorkspaces, http.StatusOK, "Change a workspace",
		func(s *Service, r *http.Request, c v1Caller, in control.UpdateInput) (control.Workspace, error) {
			in.Name = r.PathValue("name")
			return s.Update(r.Context(), c.user, in)
		}),
	route("deleteWorkspace", "DELETE /workspaces/{name}", workspace.ScopeWorkspaces, http.StatusOK, "Delete a workspace and its home directory for good",
		func(s *Service, r *http.Request, c v1Caller, _ noBody) (Deleted, error) {
			name := r.PathValue("name")
			err := s.Delete(r.Context(), workspace.Caller{User: c.user}, control.DeleteInput{Name: name, Confirm: r.URL.Query().Get("confirm")})
			return Deleted{Deleted: name}, err
		}, v1Query{"confirm", "must equal the workspace's name", true}),
	route("wakeWorkspace", "POST /workspaces/{name}/wake", workspace.ScopeWorkspaces, http.StatusOK, "Wake a workspace", named((*Service).Wake)),
	route("sleepWorkspace", "POST /workspaces/{name}/sleep", workspace.ScopeWorkspaces, http.StatusOK, "Put a workspace to sleep; its files stay", named((*Service).Sleep)),
	route("waitForWorkspace", "GET /workspaces/{name}/wait", workspace.ScopeRead, http.StatusOK, "Wait until a workspace is ready or needs its owner",
		func(s *Service, r *http.Request, c v1Caller, _ noBody) (V1Waited, error) {
			waited, err := s.Wait(r.Context(), c.user, WaitInput{Name: r.PathValue("name"), Timeout: r.URL.Query().Get("timeout")})
			return v1Waited(waited), err
		}, v1Query{"timeout", "how long to wait, such as 30s, up to 15m; 5m when absent", false}),
	route("listTemplates", "GET /templates", workspace.ScopeRead, http.StatusOK, "List saved templates",
		func(s *Service, r *http.Request, c v1Caller, _ noBody) (control.TemplateList, error) {
			return s.Templates(r.Context(), c.user, struct{}{})
		}),
	route("connectComputer", "POST /computers", workspace.ScopeSSH, http.StatusCreated, "Register an SSH key that logs in to every workspace", (*Service).v1Connect),
	route("listTasks", "GET /workspaces/{name}/tasks", workspace.ScopeRead, http.StatusOK, "List a workspace's agent tasks",
		func(s *Service, r *http.Request, c v1Caller, _ noBody) (task.List, error) {
			return s.Tasks(c.user).List(r.Context(), task.ListInput{Workspace: r.PathValue("name")})
		}),
	route("startTask", "POST /workspaces/{name}/tasks", workspace.ScopeTasks, http.StatusCreated, "Start an agent task, waking the workspace if it sleeps",
		func(s *Service, r *http.Request, c v1Caller, in V1Task) (task.View, error) {
			return s.Tasks(c.user).Start(r.Context(), task.StartInput{Workspace: r.PathValue("name"), Harness: in.Harness, Prompt: in.Prompt, Repo: in.Repo, Branch: in.Branch})
		}),
	route("getTask", "GET /tasks/{id}", workspace.ScopeRead, http.StatusOK, "Get a task and its answer",
		func(s *Service, r *http.Request, c v1Caller, _ noBody) (task.View, error) {
			wait := 0
			if raw := r.URL.Query().Get("wait"); raw != "" {
				var err error
				if wait, err = strconv.Atoi(raw); err != nil {
					return task.View{}, errors.New("wait must be a whole number of seconds, 0 to 60")
				}
			}
			return s.Tasks(c.user).Get(r.Context(), task.GetInput{ID: r.PathValue("id"), Wait: wait})
		}, v1Query{"wait", "seconds to wait for the task to finish, 0 to 60; 0 when absent", false}),
	route("sendToTask", "POST /tasks/{id}/messages", workspace.ScopeTasks, http.StatusOK, "Send a finished task a follow-up in the same session",
		func(s *Service, r *http.Request, c v1Caller, in V1Message) (task.View, error) {
			return s.Tasks(c.user).Send(r.Context(), task.SendInput{ID: r.PathValue("id"), Prompt: in.Prompt})
		}),
	route("cancelTask", "POST /tasks/{id}/cancel", workspace.ScopeTasks, http.StatusOK, "Stop a task",
		func(s *Service, r *http.Request, c v1Caller, _ noBody) (task.View, error) {
			return s.Tasks(c.user).Cancel(r.Context(), task.IDInput{ID: r.PathValue("id")})
		}),
}

func (s *Service) v1Account(r *http.Request, c v1Caller, _ noBody) (V1Account, error) {
	quota, err := s.Quota(r.Context(), c.user, struct{}{})
	out := V1Account{User: string(c.user), Quota: quota, Options: s.Config.FormOptions(), SSH: V1SSH{Gateway: s.Config.Gateway, HostKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(s.GatewayHostKey)))}}
	if c.app != nil {
		out.App = &V1App{Name: c.app.Name, Scopes: c.app.Scopes, ExpiresAt: c.app.ExpiresAt}
	}
	return out, err
}

func (s *Service) v1Disconnect(r *http.Request, c v1Caller, _ noBody) (V1Disconnected, error) {
	if c.app == nil {
		return V1Disconnected{}, errors.New("this isn't an app's token; revoke your own tokens on hatch's Account page")
	}
	_, err := s.revokeToken(r.Context(), c.user, func(t workspace.APIToken) bool { return t.Hash == c.app.Hash })
	if errors.Is(err, workspace.ErrNoToken) {
		err = errAppGone
	}
	return V1Disconnected{Disconnected: c.app.Name}, err
}

func (s *Service) v1Connect(r *http.Request, c v1Caller, in V1Computer) (V1Connected, error) {
	pathless := in.IdentityFile == ""
	if pathless {
		in.IdentityFile = "~/.ssh/hatch"
	}
	out, err := s.connectFor(r.Context(), c, in)
	if pathless {
		out.SSHConfig = ""
	}
	return V1Connected{Computer: out.Computer, ExpiresAt: out.ExpiresAt, SSHConfig: out.SSHConfig, Hosts: out.Hosts}, err
}

func (s *Service) connectFor(ctx context.Context, c v1Caller, in V1Computer) (Connected, error) {
	if c.app == nil {
		return s.ConnectComputer(ctx, workspace.Caller{User: c.user}, "the hatch API", ConnectComputerInput{Computer: in.Computer, PublicKey: in.PublicKey, IdentityFile: in.IdentityFile})
	}
	if !identityFile.MatchString(in.IdentityFile) {
		return Connected{}, ErrIdentityFile
	}
	return s.connect(ctx, c.user, in.IdentityFile, func(user *hatchv1alpha1.User, k workspace.Keys) (workspace.Keys, workspace.Computer, error) {
		if !slices.ContainsFunc(sandbox.TokensOf(user), func(t workspace.APIToken) bool { return t.Hash == c.app.Hash }) {
			return workspace.Keys{}, workspace.Computer{}, errAppGone
		}
		return k.ConnectApp(*c.app, in.Computer, in.PublicKey, s.Now())
	})
}

func (s *webServer) v1Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+v1Prefix+"/openapi.json", func(w http.ResponseWriter, _ *http.Request) {
		spec, err := openAPI()
		if err != nil {
			s.log.Error("couldn't write the OpenAPI document", "err", err)
			writeJSONError(w, http.StatusInternalServerError, "hatch couldn't write its OpenAPI document")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(spec)
	})
	for _, op := range v1Routes {
		mux.Handle(op.method+" "+v1Prefix+op.path, s.v1Authed(op))
	}
}

func (s *webServer) v1Authed(op v1Route) http.Handler {
	own := s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		op.serve(s, w, r, v1Caller{user: user})
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme, raw, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		raw = strings.TrimSpace(raw)
		if !strings.EqualFold(scheme, "Bearer") || !workspace.IsAppToken(raw) {
			own.ServeHTTP(w, r)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "hatch couldn't read the body: "+err.Error())
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		user, token, err := s.service.appCaller(r.Context(), raw)
		switch {
		case errors.Is(err, workspace.ErrTokenUnknown):
			s.respond(w, 0, nil, errAppGone)
		case err != nil:
			s.log.Error("couldn't check an app's token", "err", err)
			writeJSONError(w, http.StatusInternalServerError, "the hatch API couldn't check the token; try again later")
		case op.scope != "" && !slices.Contains(token.Scopes, op.scope):
			writeJSONError(w, http.StatusForbidden, fmt.Sprintf("this app wasn't given the %q scope; disconnect it in hatch, then connect it again and ask for it", op.scope))
		default:
			op.serve(s, w, r, v1Caller{user: user, app: &token})
		}
	})
}
