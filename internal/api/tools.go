package api

import (
	"context"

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
)

// NewServer returns an MCP server whose tools act as caller.
func (s *Service) NewServer(caller workspace.Name, version string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "hatch", Version: version}, &mcp.ServerOptions{
		Instructions: "Manage your hatch workspaces: Kubernetes pods you reach over SSH through the hatch gateway. " +
			"Every tool sees only the workspaces of the User your SSH key belongs to.",
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "list_workspaces", Annotations: readOnly,
		Description: "List your workspaces with their state, image, size and SSH command.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, WorkspaceList, error) {
		views, err := s.List(ctx, caller)
		return nil, WorkspaceList{Workspaces: views}, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "get_workspace", Annotations: readOnly,
		Description: "Show one workspace, with a ~/.ssh/config entry to reach it. The entry sets IdentitiesOnly so the client offers one key, which a suspended workspace needs to wake; point IdentityFile at the key you registered with hatch.",
	}, tool(caller, s.Get))
	mcp.AddTool(server, &mcp.Tool{
		Name: "create_workspace", Annotations: additive,
		Description: "Create a persistent workspace from an allowed image and a size. Counts against your quota. Its home directory survives sleep, restarts and image changes.",
	}, tool(caller, s.Create))
	mcp.AddTool(server, &mcp.Tool{
		Name: "request_workspace", Annotations: additive,
		Description: "Take a ready workspace from a warm pool. It's deleted, home directory included, when its ttl ends. For short jobs and parallel agents.",
	}, tool(caller, s.Request))
	mcp.AddTool(server, &mcp.Tool{
		Name: "update_workspace", Annotations: destructive,
		Description: "Change a workspace's image, size or ttl. A new image or size restarts a running workspace's pod, ending its processes; the home directory stays.",
	}, tool(caller, s.Update))
	mcp.AddTool(server, &mcp.Tool{
		Name: "sleep_workspace", Annotations: idempotent,
		Description: "Suspend a workspace: its pod stops and its home directory stays. ssh or wake_workspace starts it again.",
	}, tool(caller, s.Sleep))
	mcp.AddTool(server, &mcp.Tool{
		Name: "wake_workspace", Annotations: idempotent,
		Description: "Resume a suspended workspace. It reports starting until its pod is ready.",
	}, tool(caller, s.Wake))
	mcp.AddTool(server, &mcp.Tool{
		Name: "delete_workspace", Annotations: destructive,
		Description: "Delete a workspace and its home volume for good. Set confirm to the workspace's name.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in control.DeleteInput) (*mcp.CallToolResult, Deleted, error) {
		if err := s.Delete(ctx, caller, in); err != nil {
			return nil, Deleted{}, err
		}
		return nil, Deleted{Deleted: in.Name}, nil
	})
	return server
}

func tool[In any](caller workspace.Name, op func(context.Context, workspace.Name, In) (control.Workspace, error)) mcp.ToolHandlerFor[In, control.Workspace] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, control.Workspace, error) {
		w, err := op(ctx, caller, in)
		return nil, w, err
	}
}
