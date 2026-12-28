package api

import (
	"context"
	"fmt"
	"maps"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Harville-Labs/hatch/crew/tools"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

type WorkspaceList struct {
	Workspaces []control.Workspace `json:"workspaces"`
}

type Deleted struct {
	Deleted string `json:"deleted"`
}

func hint(b bool) *bool { return &b }

var (
	readOnly    = &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: hint(false)}
	additive    = &mcp.ToolAnnotations{DestructiveHint: hint(false), OpenWorldHint: hint(false)}
	idempotent  = &mcp.ToolAnnotations{DestructiveHint: hint(false), IdempotentHint: true, OpenWorldHint: hint(false)}
	destructive = &mcp.ToolAnnotations{DestructiveHint: hint(true), OpenWorldHint: hint(false)}
	building    = &mcp.ToolAnnotations{DestructiveHint: hint(false), OpenWorldHint: hint(true)}
	watching    = &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: hint(false)}
)

// NewServer returns an MCP server whose tools act as caller's User. It lists
// the account tools from the start when all is set, and otherwise once the
// session calls get_setup or one of them.
func (s *Service) NewServer(caller workspace.Caller, version string, all bool) *mcp.Server {
	user := caller.User
	server := mcp.NewServer(&mcp.Implementation{Name: "hatch", Version: version}, &mcp.ServerOptions{
		Instructions: "Manage your hatch workspaces: persistent Linux machines you reach over SSH through the hatch gateway, or drive from an agent app with Remote Control. " +
			"Every tool sees only the workspaces of the User you connected as. " +
			"Set yourself up first: call get_setup, do each next step whose by is you with its tool, and send the owner the url of each step whose by is owner, since only a person can sign in to Claude, link GitHub or GitLab, or make an API token; then call get_setup again. " +
			"get_setup also adds the tools that change your account to this session: set_credential stores a provider key or token as an environment variable in every workspace, and add_model_server adds a model server for OpenCode; no tool ever shows a key, token, code or credential's value back. " +
			"To give someone a machine for an agent app: create_workspace with remoteControl set to the harness (claude, codex, t3, opencode, antigravity or scuttle), and wait set, then wait_workspace until it reports connected, and pass on its remoteControlUrl or remoteControlName. " +
			"To connect this computer over SSH (\"connect me to my hatch machine\"): if it has no key for hatch, generate one with `ssh-keygen -t ed25519 -N '' -f ~/.ssh/hatch_<computer>`, " +
			"call connect_computer with the .pub line, the computer's name and that path, write the sshConfig it answers into ~/.ssh/config, replacing Host blocks of the same name, then `ssh <workspace>` works. " +
			"To make a machine show up in this computer's desktop apps too, do that again with the same key after you create it, and add each entry of desktopApps that the file it names lacks, for the apps installed here. " +
			"Never send a private key; the key expires after 30 days unless you connect again. " +
			"To run on a CPU architecture, set create_workspace's arch to amd64 or arm64, one of those get_quota lists as having nodes; it can't change later. " +
			"To work in a workspace from here, use run_command, read_file and write_file; no SSH key is needed. " +
			"When a job needs more CPU, memory or a GPU than your machine has, or parts of it can run in parallel, call spawn_agent: one call starts another agent on its own machine from a copy of your repository, uncommitted changes included; get_task follows it and collect_agent merges its changes back. get_quota lists the sizes and how much you have left. " +
			"When the owner says they are about to leave, or asks to move this thread or session to another machine, call move_session and run the command it answers: this conversation and its uncommitted work carry on in a workspace, and the owner gets a link to open. " +
			"To hand coding work to an agent on the owner's subscriptions: start_task with a workspace, or a group to have hatch spread tasks over several machines, a harness (claude, codex or opencode) and prompt, then get_task with wait until it finishes. " + tools.Instructions,
	})
	known := map[string]bool{}
	account := &accountTools{add: func() { s.addAccountTools(server, map[string]bool{}, caller) }, names: map[string]bool{}}
	s.addAccountTools(mcp.NewServer(&mcp.Implementation{Name: "hatch"}, nil), account.names, caller)
	maps.Copy(known, account.names)
	server.AddReceivingMiddleware(s.Metrics.countToolCalls(known), s.keepEgress(caller), account.offer)
	if all {
		account.offerNow()
	}
	addTool(server, known, &mcp.Tool{
		Name: "list_workspaces", Annotations: readOnly,
		Description: "List your workspaces with their state, image, size, CPU and memory requests and limits, disk and SSH command.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, WorkspaceList, error) {
		views, err := s.List(ctx, user)
		return nil, WorkspaceList{Workspaces: views}, err
	})
	addTool(server, known, &mcp.Tool{
		Name: "get_workspace", Annotations: readOnly,
		Description: "Show one workspace, with a ~/.ssh/config entry to reach it. The entry sets IdentitiesOnly so the client offers one key, which a suspended workspace needs to wake; point IdentityFile at the key you registered with hatch.",
	}, tool(user, s.Get))
	addTool(server, known, &mcp.Tool{
		Name: "get_quota", Annotations: readOnly,
		Description: "Show your quota and what your workspaces count against it now: workspaces, CPU and memory limits, and volume storage. create_workspace, request_workspace and update_workspace refuse a change that raises a total past the quota. " +
			"Also lists the CPU architectures create_workspace's arch may name: those with a node ready to run workspaces.",
	}, tool(user, s.Quota))
	addTool(server, known, &mcp.Tool{
		Name: "git_logins", Annotations: readOnly,
		Description: "Report whether GitHub and GitLab are linked for your workspaces, and as which account on which host. A linked forge's gh or glab and git over HTTPS work in every workspace. " +
			"Only the owner links a forge: when one you need isn't linked, send them the page howTo names. This tool never starts a sign-in.",
	}, tool(user, s.GitLogins))
	addTool(server, known, &mcp.Tool{
		Name: "create_workspace", Annotations: additive,
		Description: "Create a persistent workspace. Every input is optional: {} makes one from hatch's own image at the default size, with a generated name. Without an image it follows hatch's default image: when hatch is upgraded it moves to the new release at its next start, or restarts onto it once nobody has used it for a while. An image you give stays pinned. Counts against your quota. Its home directory survives sleep, restarts and image changes. " +
			"With remoteControl it runs each harness's Remote Control, so claude.ai/code, the Claude apps, ChatGPT, T3 Code, OpenCode, Antigravity or Scuttle can drive it from anywhere. It sleeps once nobody drives it for its idle timeout; wake_workspace wakes it and Remote Control connects again. " +
			"With repo it clones that repository into ~/work when it first starts, then runs setup there. With template it starts from one of your saved templates (list_templates), and any other non-empty input replaces the template's; false or empty can't clear a template's setting. " +
			"Set wait to get it back ready to use in one call; without it, call wait_workspace next. " + s.Config.SizeGuide(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in control.CreateInput) (*mcp.CallToolResult, Started, error) {
		w, err := s.Create(ctx, user, in)
		if err != nil {
			return nil, Started{}, err
		}
		return nil, s.started(ctx, user, w, in.Wait), nil
	})
	addTool(server, known, &mcp.Tool{
		Name: "list_templates", Annotations: readOnly,
		Description: "List your saved workspace templates: named create_workspace settings such as image, size, Remote Control harnesses, a repo to clone and a setup command. create_workspace with template set to one's name makes a workspace from it.",
	}, tool(user, s.Templates))
	addTool(server, known, &mcp.Tool{
		Name: "save_template", Annotations: idempotent,
		Description: "Save create_workspace settings under a name, replacing your template of that name. It is checked as a create would be, so a template that saves also creates. Answers every template you have.",
	}, tool(user, s.SaveTemplate))
	addTool(server, known, &mcp.Tool{
		Name: "delete_template", Annotations: destructive,
		Description: "Delete one of your saved templates. Workspaces made from it keep running unchanged.",
	}, tool(user, s.DeleteTemplate))
	s.checkpointTools(server, known, user)
	s.addSpawnTools(server, known, caller)
	s.addMoveTool(server, known, caller)
	addTool(server, known, &mcp.Tool{
		Name: "wait_workspace", Annotations: watching,
		Description: "Wait until a workspace runs, its repo is cloned and its setup command done, and each of its Remote Control harnesses is connected, or one needs you (a sign-in, or a failure), or the timeout passes (5m by default). " +
			"Answers the workspace with its ssh command and ~/.ssh/config entry, each harness's state, the link to its environment and the name its app shows, and next: what to do now.",
	}, tool(user, s.Wait))
	addTool(server, known, &mcp.Tool{
		Name: "connect_computer", Annotations: additive,
		Description: "Let this computer reach every workspace of yours over SSH. Generate a key here first, such as `ssh-keygen -t ed25519 -N '' -f ~/.ssh/hatch_<computer>`, and send only its public half. " +
			"Connecting the same computer name again replaces its key and renews it; the key stops working after expiresIn, 30 days by default. " +
			"Answers sshConfig: write it into ~/.ssh/config, replacing Host blocks of the same name, and `ssh <workspace>` works. Answers desktopApps too: the entries that show the workspaces in the Claude and ChatGPT desktop apps; add those missing for the apps installed here. Call it again with the same key after you create a workspace. A session from inside a workspace can't call it unless the administrator allows it.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in ConnectComputerInput) (*mcp.CallToolResult, Connected, error) {
		out, err := s.ConnectComputer(ctx, caller, clientOf(req), in)
		return nil, out, err
	})
	addTool(server, known, &mcp.Tool{
		Name: "disconnect_computer", Annotations: destructive,
		Description: "Remove the key connect_computer added for a computer, so it can no longer reach your workspaces. A session from inside a workspace can't call it unless the administrator allows it.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in DisconnectComputerInput) (*mcp.CallToolResult, Disconnected, error) {
		out, err := s.DisconnectComputer(ctx, caller, in)
		return nil, out, err
	})
	addTool(server, known, &mcp.Tool{
		Name: "request_workspace", Annotations: additive,
		Description: "Take a ready workspace from a warm pool. It's deleted, home directory included, when its ttl ends. For short jobs and parallel agents.",
	}, tool(user, s.Request))
	addTool(server, known, &mcp.Tool{
		Name: "update_workspace", Annotations: destructive,
		Description: "Change a workspace's image, size, ttl, egress or Remote Control harnesses. A named image stays pinned; image default makes it follow hatch's default image to each new release. Its arch, disk, docker and desktop are set at creation and can't change. A new size resizes a running workspace's pod in place, keeping its processes, when the runtime can: more CPU or memory, or less CPU under runc. Otherwise, and for a new image or set of Remote Control harnesses, the pod restarts, ending its processes, and the change takes effect when it starts again; the home directory stays. The result's change says which happened and restartReason why a new size restarted. " + s.Config.SizeGuide(),
	}, tool(user, s.Update))
	addTool(server, known, &mcp.Tool{
		Name: "sleep_workspace", Annotations: idempotent,
		Description: "Suspend a workspace: its pod stops and its home directory stays. ssh or wake_workspace starts it again.",
	}, tool(user, s.Sleep))
	addTool(server, known, &mcp.Tool{
		Name: "wake_workspace", Annotations: idempotent,
		Description: "Resume a suspended workspace. Set wait to get it back ready to use in one call; without it, it reports starting until its pod is ready. Refused while your running workspaces leave too little quota for it.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in WakeInput) (*mcp.CallToolResult, Started, error) {
		w, err := s.Wake(ctx, user, control.NameInput{Name: in.Name})
		if err != nil {
			return nil, Started{}, err
		}
		return nil, s.started(ctx, user, w, in.Wait), nil
	})
	addTool(server, known, &mcp.Tool{
		Name: "delete_workspace", Annotations: destructive,
		Description: "Delete a workspace and its home volume for good. Set confirm to the workspace's name.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in control.DeleteInput) (*mcp.CallToolResult, Deleted, error) {
		if err := s.Delete(ctx, caller, in); err != nil {
			return nil, Deleted{}, err
		}
		return nil, Deleted{Deleted: in.Name}, nil
	})
	addTool(server, known, &mcp.Tool{
		Name: "screenshot_workspace", Annotations: readOnly,
		Description: "Show the current screen of a running workspace's desktop as a PNG image. Only workspaces created with desktop have one. " +
			"To click and type on it, run the hatch-computer MCP server inside the workspace.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in control.NameInput) (*mcp.CallToolResult, any, error) {
		data, err := s.Screenshot(ctx, user, in)
		if err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.ImageContent{Data: data, MIMEType: "image/png"}}}, nil, nil
	})
	addTool(server, known, &mcp.Tool{
		Name: "build_image", Annotations: building,
		Description: fmt.Sprintf("Build a workspace image from a Dockerfile, in an isolated pod with internet access, and push it. "+
			"The stage it builds must start FROM %s with a tag or digest. "+
			"Waits up to %s; a build still running then is reported as running, and build_status keeps waiting for it. "+
			"A succeeded build reports the image pinned by digest: pass it to update_workspace to restart a workspace on it with the same home directory. "+
			"One build per User at a time.", s.Config.Images.BuildBase, s.Config.Builds.Wait.Duration),
	}, tool(user, s.Build))
	addTool(server, known, &mcp.Tool{
		Name: "build_status", Annotations: watching,
		Description: fmt.Sprintf("Wait up to %s for a build from build_image, then report its state, the image it pushed and the end of its log.", s.Config.Builds.Wait.Duration),
	}, tool(user, s.BuildStatus))
	addTool(server, known, &mcp.Tool{
		Name: getSetup, Annotations: readOnly,
		Description: "Call this first. Checks your hatch account in one call: the shared Claude login and GitHub and GitLab links, model servers and their latest check, credential names, templates, API tokens, computers and SSH keys, and quota. " +
			"next lists what is left: do each step whose by is you with its tool, and send the owner the url of each step whose by is owner, since only a person can sign in, link a forge or make an API token. Never answers a key, token, code or credential's value. " +
			"It also adds the tools that change the account to this session: credentials and model servers.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, Setup, error) {
		out, err := s.GetSetup(ctx, caller)
		return nil, out, err
	})
	s.addCommandTools(server, known, user)
	for _, name := range tools.Add(server, s.Tasks(user), true) {
		known[name] = true
	}
	return server
}

func addTool[In, Out any](server *mcp.Server, known map[string]bool, t *mcp.Tool, h mcp.ToolHandlerFor[In, Out]) {
	known[t.Name] = true
	mcp.AddTool(server, t, h)
}

func tool[In, Out any](caller workspace.Name, op func(context.Context, workspace.Name, In) (Out, error)) mcp.ToolHandlerFor[In, Out] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		out, err := op(ctx, caller, in)
		return nil, out, err
	}
}

func clientOf(req *mcp.CallToolRequest) string {
	if req == nil || req.Session == nil {
		return "an MCP client"
	}
	params := req.Session.InitializeParams()
	if params == nil || params.ClientInfo == nil || params.ClientInfo.Name == "" {
		return "an MCP client"
	}
	name := []rune(strings.TrimSpace(params.ClientInfo.Name + " " + params.ClientInfo.Version))
	return string(name[:min(len(name), maxClientName)])
}

const maxClientName = 128
