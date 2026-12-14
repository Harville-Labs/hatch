package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

var ErrNotOperator = errors.New("only an operator may see every User and workspace or act on another User's workspace; the chart's api.operators lists the Users who may")

type FleetWorkspaceList struct {
	Workspaces []control.FleetWorkspace `json:"workspaces"`
}

type FleetUserList struct {
	Users []control.FleetUser `json:"users"`
}

// OperatorAction is one change an operator made to a workspace, and the
// owner it belonged to.
type OperatorAction struct {
	Action    string `json:"action"`
	Workspace string `json:"workspace"`
	Owner     string `json:"owner"`
}

func (s *Service) FleetWorkspaces(ctx context.Context, caller workspace.Name) ([]control.FleetWorkspace, error) {
	if !s.Config.Operator(caller) {
		return nil, ErrNotOperator
	}
	sandboxes, err := s.Fleet.Workspaces(ctx)
	if err != nil {
		return nil, err
	}
	return s.Config.FleetWorkspaces(sandboxes), nil
}

func (s *Service) FleetUsers(ctx context.Context, caller workspace.Name) ([]control.FleetUser, error) {
	if !s.Config.Operator(caller) {
		return nil, ErrNotOperator
	}
	users, err := s.Fleet.Users(ctx)
	if err != nil {
		return nil, err
	}
	sandboxes, err := s.Fleet.Workspaces(ctx)
	if err != nil {
		return nil, err
	}
	return s.Config.FleetUsers(users, sandboxes), nil
}

// OperatorSetMode sleeps or wakes any User's workspace.
func (s *Service) OperatorSetMode(ctx context.Context, caller workspace.Name, raw string, mode agentsv1beta1.SandboxOperatingMode) (OperatorAction, error) {
	action := OperatorAction{Action: "wake", Workspace: raw}
	if mode == agentsv1beta1.SandboxOperatingModeSuspended {
		action.Action = "sleep"
	}
	sb, err := s.anyWorkspace(ctx, caller, raw)
	if err != nil {
		return action, err
	}
	action.Owner = sb.Labels[workspace.OwnerLabel]
	_, err = s.Fleet.SetMode(ctx, workspace.Name(sb.Name), mode)
	return action, err
}

// OperatorDelete deletes any User's workspace once in.Confirm names it.
func (s *Service) OperatorDelete(ctx context.Context, caller workspace.Name, in control.DeleteInput) (OperatorAction, error) {
	action := OperatorAction{Action: "delete", Workspace: in.Name}
	sb, err := s.anyWorkspace(ctx, caller, in.Name)
	if err != nil {
		return action, err
	}
	action.Owner = sb.Labels[workspace.OwnerLabel]
	if _, err := control.ParseDelete(in); err != nil {
		return action, err
	}
	defer s.lock(workspace.Name(action.Owner))()
	return action, s.Fleet.Delete(ctx, sb)
}

// anyWorkspace returns the hatch workspace named, whoever owns it, to an
// operator, and the same not-found error for a missing Sandbox and one that
// isn't a workspace.
func (s *Service) anyWorkspace(ctx context.Context, caller workspace.Name, raw string) (*agentsv1beta1.Sandbox, error) {
	if !s.Config.Operator(caller) {
		return nil, ErrNotOperator
	}
	name, err := workspace.ParseName(raw)
	if err != nil {
		return nil, err
	}
	sb, err := s.Fleet.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	if sb == nil || sb.Labels[workspace.Label] != "true" {
		return nil, fmt.Errorf("workspace %s: %w", name, workspace.ErrNotFound)
	}
	return sb, nil
}

func (s *webServer) operatorRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/admin/workspaces", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		views, err := s.service.FleetWorkspaces(r.Context(), user)
		s.respond(w, http.StatusOK, FleetWorkspaceList{Workspaces: views}, err)
	}))
	mux.Handle("GET /api/admin/users", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		views, err := s.service.FleetUsers(r.Context(), user)
		s.respond(w, http.StatusOK, FleetUserList{Users: views}, err)
	}))
	for path, mode := range map[string]agentsv1beta1.SandboxOperatingMode{
		"sleep": agentsv1beta1.SandboxOperatingModeSuspended,
		"wake":  agentsv1beta1.SandboxOperatingModeRunning,
	} {
		mux.Handle("POST /api/admin/workspaces/{name}/"+path, s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
			action, err := s.service.OperatorSetMode(r.Context(), user, r.PathValue("name"), mode)
			s.audit(user, action, err)
			s.respond(w, http.StatusOK, action, err)
		}))
	}
	mux.Handle("DELETE /api/admin/workspaces/{name}", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		in := control.DeleteInput{Name: r.PathValue("name"), Confirm: r.URL.Query().Get("confirm")}
		action, err := s.service.OperatorDelete(r.Context(), user, in)
		s.audit(user, action, err)
		s.respond(w, http.StatusOK, action, err)
	}))
}

// audit logs every operator action, done or refused, at info level with the
// User who asked.
func (s *webServer) audit(operator workspace.Name, a OperatorAction, err error) {
	result := "done"
	if err != nil {
		result = "refused"
	}
	s.log.Info("operator action", "audit", true, "operator", string(operator), "action", a.Action,
		"workspace", a.Workspace, "owner", a.Owner, "result", result, "err", err)
}
