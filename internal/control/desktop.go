package control

// WorkspaceHome is the home directory of every workspace, on its volume.
const WorkspaceHome = "/home/hatch"

// DesktopApp is what puts a computer's workspaces in one desktop app on it: a
// JSON file the app reads at its start, and the entries to merge into it.
type DesktopApp struct {
	App   string `json:"app"`
	File  string `json:"file" jsonschema:"the JSON file on this computer the app reads its remote machines from"`
	Merge any    `json:"merge" jsonschema:"what to add to file: only the entries whose mergeBy value it lacks. Leave every key and entry it has as it is"`
	By    string `json:"mergeBy" jsonschema:"the field that tells whether file already has an entry of the list in merge"`
	Then  string `json:"then" jsonschema:"what makes the app show them"`
}

type claudeHost struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	SSHHost string `json:"sshHost"`
}

type codexHost struct {
	SSHAlias string         `json:"sshAlias"`
	Projects []codexProject `json:"projects"`
}

type codexProject struct {
	RemotePath string `json:"remotePath"`
	Label      string `json:"label"`
}

// DesktopApps are the entries that show the named workspaces in the desktop
// apps that read remote machines from a file. Each entry names the Host that
// SSHConfigEntry writes, so ~/.ssh/config alone holds the address and key.
func DesktopApps(names []string) []DesktopApp {
	if len(names) == 0 {
		return []DesktopApp{}
	}
	claude, codex := make([]claudeHost, len(names)), make([]codexHost, len(names))
	for i, name := range names {
		label := "hatch: " + name
		claude[i] = claudeHost{ID: "hatch-" + name, Name: label, SSHHost: name}
		codex[i] = codexHost{SSHAlias: name, Projects: []codexProject{{RemotePath: WorkspaceHome, Label: label}}}
	}
	return []DesktopApp{
		{
			App: "Claude", File: "~/.claude/settings.json", By: "id",
			Merge: map[string]any{"sshConfigs": claude},
			Then:  "restart the Claude app, then pick the workspace in the environment selector",
		},
		{
			App: "ChatGPT (Codex)", File: "~/.codex/codex-app/config.json", By: "sshAlias",
			Merge: map[string]any{"version": 1, "remoteConnections": codex},
			Then:  "restart the ChatGPT app; Codex must be signed in in the workspace",
		},
	}
}
