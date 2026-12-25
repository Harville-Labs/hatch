package v1alpha1

// WorkspaceTemplate is a saved set of create_workspace inputs under a name,
// from which the User makes new workspaces.
type WorkspaceTemplate struct {
	// Name is the template's name, a DNS label.
	// +required
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`
	Name string `json:"name" jsonschema:"template name: a DNS label of at most 63 lowercase letters, digits or '-'; saving a name you have replaces that template"`

	WorkspaceSettings `json:",inline"`
}

// WorkspaceSettings are the create_workspace inputs other than the
// workspace's name. The hatch API checks them the same way whether they come
// from a create or a template.
type WorkspaceSettings struct {
	// +optional
	// +kubebuilder:validation:MaxLength=512
	Image string `json:"image,omitempty" jsonschema:"container image; must be in the allowed list; empty or default means hatch's own workspace image, which ships every Remote Control harness, kept on the latest release hatch runs; a named image stays pinned"`
	// +optional
	// +kubebuilder:validation:MaxLength=63
	Size string `json:"size,omitempty" jsonschema:"size name; empty means the default size"`
	// +optional
	// +kubebuilder:validation:MaxLength=32
	Disk string `json:"disk,omitempty" jsonschema:"home volume size such as 20Gi; empty means the default; can't change later"`
	// +optional
	// +kubebuilder:validation:MaxLength=32
	TTL string `json:"ttl,omitempty" jsonschema:"stop the workspace after this long, such as 8h; its home is kept; empty means never"`
	// +optional
	// +kubebuilder:validation:MaxLength=32
	IdleTimeout string `json:"idleTimeout,omitempty" jsonschema:"sleep after nothing has used the workspace for this long, such as 30m, at least 1m; never keeps it awake; empty follows the chart's timeout. ssh or wake_workspace wakes it with its home as it was"`
	// +optional
	Docker bool `json:"docker,omitempty" jsonschema:"run a Docker daemon of its own beside the workspace; counts against the quota; can't change later"`
	// +optional
	Desktop bool `json:"desktop,omitempty" jsonschema:"run a desktop beside the workspace: an X display GUI apps open on, for computer use and screenshot_workspace; counts against the quota; can't change later"`
	// +optional
	// +kubebuilder:validation:MaxLength=16
	Arch string `json:"arch,omitempty" jsonschema:"CPU architecture to run on: amd64 or arm64; get_quota lists those the cluster has nodes for; empty means any node; can't change later"`

	// +optional
	// +listType=set
	// +kubebuilder:validation:MaxItems=8
	// +kubebuilder:validation:items:MaxLength=32
	RemoteControl []string `json:"remoteControl,omitempty" jsonschema:"harnesses whose Remote Control the workspace runs, from claude, codex, t3, opencode, antigravity and scuttle, so claude.ai/code, the Claude apps, ChatGPT, T3 Code, the OpenCode app or Antigravity can drive it from anywhere. hatch installs each missing CLI when the workspace starts and answers its first-run questions; each harness waits only for its sign-in, and Claude's uses your shared login when hatch has one. wait_workspace reports when each is connected and how to find it in its app. The workspace still sleeps once nobody drives it for its idle timeout, and Remote Control connects again when it wakes"`

	// +optional
	// +kubebuilder:validation:MaxLength=2048
	Repo string `json:"repo,omitempty" jsonschema:"git repository to clone into ~/work/<repository name> when the workspace first starts, as an https:// or ssh URL such as https://github.com/org/app.git; a private one on GitHub or GitLab clones with the account linked on the Account page; can't change later"`
	// +optional
	// +kubebuilder:validation:MaxLength=255
	Branch string `json:"branch,omitempty" jsonschema:"branch of repo to check out; empty means the repository's default branch"`
	// +optional
	// +kubebuilder:validation:MaxLength=4096
	Setup string `json:"setup,omitempty" jsonschema:"shell command to run once, as you, in the clone (or ~/work without repo) after it is made, such as 'npm ci'; it runs again on the next start until it succeeds; wait_workspace and the workspace page show whether it failed; can't change later"`

	// +optional
	Egress *Egress `json:"egress,omitempty" jsonschema:"limit what the workspace reaches to a list of domains, through hatch's egress proxy; the workspace then has no DNS and no other way out. Omitted means the administrator's default, which may be no limit"`
}
