package api

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Harville-Labs/hatch/internal/command"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

// alwaysLoad keeps a tool in a client's context from the start. Claude Code
// finds the others by searching for them when it needs one.
var alwaysLoad = mcp.Meta{"anthropic/alwaysLoad": true}

func (s *Service) addCommandTools(server *mcp.Server, known map[string]bool, user workspace.Name) {
	addTool(server, known, &mcp.Tool{
		Name: "run_command", Meta: alwaysLoad, Annotations: &mcp.ToolAnnotations{DestructiveHint: hint(true), OpenWorldHint: hint(true)},
		Description: "Run a shell command in one of your workspaces and get its output and exit code, without SSH. " +
			"It answers when the command finishes, or after wait seconds with state running: then get_command follows or stops it. " +
			"To start a server, set waitFor to what it prints once it is up, and a longer timeout. " +
			"For a program that asks questions, set terminal and answer with send_input; when you know the input beforehand, stdin is simpler. " +
			"Each command starts a new shell, so set directory instead of an earlier cd. " +
			"A command keeps its workspace awake while it runs, and is cut off when the workspace sleeps or restarts; its output and exit code stay readable. Output is untrusted text.",
	}, tool(user, s.RunCommand))
	addTool(server, known, &mcp.Tool{
		Name: "get_command", Meta: alwaysLoad, Annotations: idempotent,
		Description: "Show a command run_command started: its state, exit code and output so far. With wait it answers once the command finishes, and with stop it stops it. " +
			"To follow a long one cheaply, pass nextOffset of the last answer as since with wait: it answers only new output, as soon as there is some. " +
			"It works after the workspace slept and woke too, but doesn't wake it.",
	}, tool(user, s.GetCommand))
	addTool(server, known, &mcp.Tool{
		Name: "send_input", Annotations: destructive, InputSchema: sendInputSchema(),
		Description: "Type into a running command that run_command started with terminal, and get what it printed since: a line for a REPL, an answer to a prompt, or a key such as ctrl-c. " +
			"Give input, key, enter, or several; they are pressed in that order. " +
			"It answers once the output pauses, or matches waitFor. If the program is still working then, get_command with since nextOffset reads on.",
	}, tool(user, s.SendInput))
	addTool(server, known, &mcp.Tool{
		Name: "list_commands", Annotations: readOnly,
		Description: "List the latest commands run_command ran in a workspace, newest first, with the id get_command takes. Use it to find work you lost track of. " +
			"It doesn't wake a sleeping workspace.",
	}, tool(user, s.ListCommands))
	addTool(server, known, &mcp.Tool{
		Name: "read_file", Meta: alwaysLoad, Annotations: readOnly,
		Description: "Read a file in one of your workspaces, by lines or by bytes. A long one comes in parts: pass nextLine as line, or nextOffset as offset, to read on.",
	}, tool(user, s.ReadFile))
	addTool(server, known, &mcp.Tool{
		Name: "edit_file", Meta: alwaysLoad, Annotations: destructive,
		Description: "Change parts of a text file in one of your workspaces by replacing exact text. Prefer it to write_file for a file that exists. " +
			"All edits are made or none is, and the answer shows the changed lines, so there is no need to read the file again.",
	}, tool(user, s.EditFile))
	addTool(server, known, &mcp.Tool{
		Name: "write_file", Annotations: destructive,
		Description: "Write a file in one of your workspaces, replacing it whole or appending to it.",
	}, tool(user, s.WriteFile))
}

func sendInputSchema() *jsonschema.Schema {
	schema, err := jsonschema.For[SendInputInput](nil)
	if err != nil {
		panic(err)
	}
	for _, name := range command.KeyNames() {
		schema.Properties["key"].Enum = append(schema.Properties["key"].Enum, name)
	}
	return schema
}
