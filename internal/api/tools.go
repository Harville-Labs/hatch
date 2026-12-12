package api

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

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

// NewServer returns an MCP server whose tools act as caller's User.
func (s *Service) NewServer(caller workspace.Caller, version string) *mcp.Server {
	user := caller.User
	server := mcp.NewServer(&mcp.Implementation{Name: "hatch", Version: version}, &mcp.ServerOptions{
		Instructions: "Manage your hatch workspaces: Kubernetes pods you reach over SSH through the hatch gateway. " +
			"Every tool sees only the workspaces of the User you connected as.",
	})
	known := map[string]bool{}
	server.AddReceivingMiddleware(s.Metrics.countToolCalls(known))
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
		Description: "Show your quota and what your workspaces count against it now: workspaces, CPU and memory limits, and volume storage. create_workspace, request_workspace and update_workspace refuse a change that raises a total past the quota.",
	}, tool(user, s.Quota))
	addTool(server, known, &mcp.Tool{
		Name: "create_workspace", Annotations: additive,
		Description: "Create a persistent workspace from an allowed image and a size. Counts against your quota. Its home directory survives sleep, restarts and image changes. " +
			"With remoteControl it runs each harness's Remote Control, so claude.ai/code, the Claude apps or ChatGPT can drive it from anywhere, and it is never suspended for idleness. " + s.Config.SizeGuide(),
	}, tool(user, s.Create))
	addTool(server, known, &mcp.Tool{
		Name: "request_workspace", Annotations: additive,
		Description: "Take a ready workspace from a warm pool. It's deleted, home directory included, when its ttl ends. For short jobs and parallel agents.",
	}, tool(user, s.Request))
	addTool(server, known, &mcp.Tool{
		Name: "update_workspace", Annotations: destructive,
		Description: "Change a workspace's image, size, ttl or Remote Control harnesses. A new image, size or set of Remote Control harnesses restarts a running workspace's pod, ending its processes, and takes effect when it starts again; the home directory stays. " + s.Config.SizeGuide(),
	}, tool(user, s.Update))
	addTool(server, known, &mcp.Tool{
		Name: "sleep_workspace", Annotations: idempotent,
		Description: "Suspend a workspace: its pod stops and its home directory stays. ssh or wake_workspace starts it again.",
	}, tool(user, s.Sleep))
	addTool(server, known, &mcp.Tool{
		Name: "wake_workspace", Annotations: idempotent,
		Description: "Resume a suspended workspace. It reports starting until its pod is ready.",
	}, tool(user, s.Wake))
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
