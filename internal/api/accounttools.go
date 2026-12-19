package api

import (
	"context"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

// ErrAccountFromWorkspace refuses, from inside a workspace, a change that
// reaches every workspace's sessions, such as a variable like LD_PRELOAD.
var ErrAccountFromWorkspace = errors.New("a session from inside a workspace can't change credentials or add and remove model servers: every workspace of yours gets them, so a process in one could run code in the others")

type ModelServerNameInput struct {
	Name string `json:"name" jsonschema:"the model server's name"`
}

type ModelServerModelsInput struct {
	Name   string   `json:"name" jsonschema:"the model server's name"`
	Models []string `json:"models" jsonschema:"the model IDs OpenCode offers, from the server's /v1/models as a check lists them; empty offers none"`
}

type CredentialInput struct {
	Name  string `json:"name" jsonschema:"the environment variable's name, such as ANTHROPIC_API_KEY or GH_TOKEN"`
	Value string `json:"value" jsonschema:"its value; hatch never shows it back"`
}

type CredentialNameInput struct {
	Name string `json:"name" jsonschema:"the environment variable's name"`
}

func (s *Service) addAccountTools(server *mcp.Server, known map[string]bool, caller workspace.Caller) {
	user := caller.User
	fromWorkspace := func(section string) error {
		if caller.Workspace != "" {
			return fmt.Errorf("%w. Call it from your own computer, or ask the owner to do it on %s", ErrAccountFromWorkspace, s.links().accountPage(section))
		}
		return nil
	}
	addTool(server, known, &mcp.Tool{
		Name: "get_setup", Annotations: readOnly,
		Description: "Call this first. Checks your hatch account in one call: the shared Claude login and GitHub and GitLab links, model servers and their latest check, credential names, templates, API tokens, computers and SSH keys, and quota. " +
			"next lists what is left: do each step whose by is you with its tool, and send the owner the url of each step whose by is owner, since only a person can sign in, link a forge or make an API token. Never answers a key, token, code or credential's value.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, Setup, error) {
		out, err := s.GetSetup(ctx, caller)
		return nil, out, err
	})
	addTool(server, known, &mcp.Tool{
		Name: "list_model_servers", Annotations: readOnly,
		Description: "List your model servers: OpenAI-compatible servers, such as vLLM, llama.cpp, Ollama or LM Studio, whose models OpenCode offers in every workspace. Answers each one's base URL, picked models and whether it has a key, never the key, and how the latest check went.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, ModelServerList, error) {
		out, err := s.ModelServers(ctx, user)
		return nil, out, err
	})
	addTool(server, known, &mcp.Tool{
		Name: "add_model_server", Annotations: idempotent,
		Description: "Add a model server, or replace yours of that name, and start a check from a workspace that asks it for its models; list_model_servers shows how the check went, and set_model_server_models picks the models. " +
			"apiKey is optional and goes only to your environment Secret; no tool shows it back. Not from inside a workspace.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in control.ModelServerInput) (*mcp.CallToolResult, ModelServerList, error) {
		if err := fromWorkspace(sectionModelServers); err != nil {
			return nil, ModelServerList{}, err
		}
		out, err := s.AddModelServer(ctx, user, in)
		return nil, out, err
	})
	addTool(server, known, &mcp.Tool{
		Name: "check_model_server", Annotations: idempotent,
		Description: "Ask a model server for its models again, from a workspace. list_model_servers shows the answer once the check finishes.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ModelServerNameInput) (*mcp.CallToolResult, ModelServerList, error) {
		out, err := s.CheckModelServer(ctx, user, in.Name)
		return nil, out, err
	})
	addTool(server, known, &mcp.Tool{
		Name: "set_model_server_models", Annotations: idempotent,
		Description: "Pick the models OpenCode offers from a model server, replacing the ones it offered.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ModelServerModelsInput) (*mcp.CallToolResult, ModelServerList, error) {
		out, err := s.SetModelServerModels(ctx, user, in.Name, control.ModelsInput{Models: in.Models})
		return nil, out, err
	})
	addTool(server, known, &mcp.Tool{
		Name: "remove_model_server", Annotations: destructive,
		Description: "Remove a model server and its key. OpenCode stops offering its models. Not from inside a workspace.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ModelServerNameInput) (*mcp.CallToolResult, ModelServerList, error) {
		if err := fromWorkspace(sectionModelServers); err != nil {
			return nil, ModelServerList{}, err
		}
		out, err := s.RemoveModelServer(ctx, user, in.Name)
		return nil, out, err
	})
	addTool(server, known, &mcp.Tool{
		Name: "list_credentials", Annotations: readOnly,
		Description: "List the names of your credentials: environment variables, such as provider API keys, that every SSH session and agent in your workspaces gets. Never their values.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, EnvList, error) {
		out, err := s.EnvNames(ctx, user)
		return nil, out, err
	})
	addTool(server, known, &mcp.Tool{
		Name: "set_credential", Annotations: idempotent,
		Description: "Set a credential: an environment variable every workspace's new sessions get, replacing one of the same name. The value goes only to your environment Secret; no tool shows it back. Answers every credential's name. Not from inside a workspace.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in CredentialInput) (*mcp.CallToolResult, EnvList, error) {
		if err := fromWorkspace(sectionCredentials); err != nil {
			return nil, EnvList{}, err
		}
		out, err := s.SetEnv(ctx, user, in.Name, EnvValueInput{Value: in.Value})
		return nil, out, err
	})
	addTool(server, known, &mcp.Tool{
		Name: "delete_credential", Annotations: destructive,
		Description: "Delete a credential. New sessions in your workspaces no longer get it. Not from inside a workspace.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in CredentialNameInput) (*mcp.CallToolResult, EnvList, error) {
		if err := fromWorkspace(sectionCredentials); err != nil {
			return nil, EnvList{}, err
		}
		out, err := s.UnsetEnv(ctx, user, in.Name)
		return nil, out, err
	})
}
