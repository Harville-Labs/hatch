package api

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

var (
	ErrEgressFromWorkspace = errors.New("a session from inside a workspace can't change what a workspace reaches; call it from your own computer")
	// ErrLimitedWorkspace refuses tools whose effects leave the workspace: with
	// them, a process under an allow list could make a workspace without one, or
	// pass data to one.
	ErrLimitedWorkspace = errors.New("this workspace may reach only listed domains, so from inside it hatch's tools only read, sleep, wake and reconnect; call this one from your own computer")
)

var limitedTools = []string{
	"list_workspaces", "get_workspace", "wait_workspace", "screenshot_workspace", "sleep_workspace", "wake_workspace", "reconnect_workspace",
	"get_quota", "git_logins", "list_templates", "build_status", "get_task", "list_tasks", "get_setup", "list_model_servers",
}

func (s *Service) keepEgress(caller workspace.Caller) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			call, ok := req.(*mcp.CallToolRequest)
			if !ok || caller.Workspace == "" || !s.Config.Egress.Enabled {
				return next(ctx, method, req)
			}
			if err := s.egressAllows(ctx, caller, call.Params); err != nil {
				res := &mcp.CallToolResult{}
				res.SetError(err)
				return res, nil
			}
			return next(ctx, method, req)
		}
	}
}

func (s *Service) egressAllows(ctx context.Context, caller workspace.Caller, call *mcp.CallToolParamsRaw) error {
	if slices.Contains(limitedTools, call.Name) {
		return nil
	}
	sb, err := s.owned(ctx, caller.User, string(caller.Workspace))
	if err != nil {
		return err
	}
	if s.Config.EgressLimits(sb) {
		return ErrLimitedWorkspace
	}
	var in map[string]json.RawMessage
	if call.Name == "update_workspace" && json.Unmarshal(call.Arguments, &in) == nil && in["egress"] != nil {
		return ErrEgressFromWorkspace
	}
	return nil
}
