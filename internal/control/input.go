package control

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/resource"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/idle"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

var (
	ErrReserved        = errors.New("the name " + string(workspace.Reserved) + " is reserved for the hatch MCP server")
	ErrImageNotAllowed = errors.New("image is not in the chart's images.allowed list or one of your own builds pinned by digest")
	ErrUnknownSize     = errors.New("unknown size")
	ErrInvalidTTL      = errors.New("ttl must be a Go duration such as 30m or 8h")
	ErrTTLTooLong      = errors.New("ttl is longer than the chart's workspaces.maxRequestTTL")
	ErrInvalidDisk     = errors.New("disk must be a positive quantity such as 20Gi")
	ErrIdleTimeout     = errors.New("idleTimeout must be a Go duration such as 30m, or never")
	ErrNotConfirmed    = errors.New("confirm must equal the workspace name to delete it")
)

const (
	// IdleTimeoutDefault makes a workspace follow the chart's idle timeout.
	IdleTimeoutDefault = "default"

	minIdleTimeout = time.Minute
)

type CreateInput struct {
	Name     string `json:"name,omitempty" jsonschema:"workspace name and SSH user: a DNS label of at most 63 lowercase letters, digits or '-'; empty picks one such as ws-k3v9q2"`
	Template string `json:"template,omitempty" jsonschema:"name of one of your saved templates, as list_templates shows them, to make the workspace from; any other non-empty input you give here replaces the template's"`

	FromCheckpoint string `json:"fromCheckpoint,omitempty" jsonschema:"name of one of your checkpoints, as list_checkpoints shows them, to copy the home directory from; not with repo, branch or setup"`

	Wait bool `json:"wait,omitempty" jsonschema:"answer once the workspace is ready to use, or after 45s with next saying what it still waits for"`

	hatchv1alpha1.WorkspaceSettings
}

type UpdateInput struct {
	Name  string `json:"name" jsonschema:"workspace name"`
	Image string `json:"image,omitempty" jsonschema:"new image, pinned until you change it; default to follow hatch's default image, the latest release hatch runs, to each new release; empty keeps the current one"`
	Size  string `json:"size,omitempty" jsonschema:"new size name; empty keeps the current one"`
	TTL   string `json:"ttl,omitempty" jsonschema:"new time to live from now, such as 8h; 0 removes the expiry; empty keeps it"`

	Egress      *hatchv1alpha1.Egress `json:"egress,omitempty" jsonschema:"new limit on what the workspace reaches; omitted keeps it. A new allow list holds within seconds; turning the limit on or off restarts the pod"`
	IdleTimeout string                `json:"idleTimeout,omitempty" jsonschema:"sleep after nothing has used the workspace for this long, such as 30m, at least 1m; never keeps it awake; default follows the chart's timeout again; empty keeps it"`

	RemoteControl *[]string `json:"remoteControl,omitempty" jsonschema:"harnesses whose Remote Control the workspace runs, from claude, codex, t3, opencode, antigravity and scuttle; an empty list turns it off; omitted keeps it. hatch installs each missing CLI when the workspace starts and answers its first-run questions; each harness waits only for its sign-in, and Claude's uses your shared login when hatch has one. wait_workspace reports when each is connected and how to find it in its app. The workspace still sleeps once nobody drives it for its idle timeout, and Remote Control connects again when it wakes"`
}

type RequestInput struct {
	Pool string `json:"pool" jsonschema:"name of the SandboxWarmPool to claim from"`
	TTL  string `json:"ttl,omitempty" jsonschema:"delete the workspace after this long, such as 1h; empty means the chart's requestTTL; at most its maxRequestTTL"`
}

type NameInput struct {
	Name string `json:"name" jsonschema:"workspace name"`
}

type DeleteInput struct {
	Name    string `json:"name" jsonschema:"workspace name"`
	Confirm string `json:"confirm,omitempty" jsonschema:"must equal name: deleting removes the workspace and its home volume for good"`
}

// Create's Image is empty for a workspace that follows hatch's default
// images.
type Create struct {
	Sidecars      []Sidecar
	Name          workspace.Name
	Image         string
	PullSecret    string
	Size          Size
	Disk          resource.Quantity
	TTL           time.Duration
	IdleTimeout   string
	Arch          Arch
	RemoteControl []Harness
	Setup         Setup
	SignInToken   string
	Egress        *EgressPolicy
}

// Update holds only the fields to change. Image is ImageDefault to follow
// hatch's default images. PullSecret, when set, is added to
// the pod's imagePullSecrets. SignInToken, when set, is given to a workspace
// with Remote Control that has no sign-in token yet.
type Update struct {
	Name       workspace.Name
	Image      string
	PullSecret string
	Size       *Size
	TTL        time.Duration
	SetTTL     bool

	IdleTimeout string

	RemoteControl    []Harness
	SetRemoteControl bool
	SignInToken      string

	// Egress is nil to keep the workspace's.
	Egress *EgressPolicy
}

type Request struct {
	Pool workspace.Name
	TTL  time.Duration
}

func (c Config) ParseCreate(caller workspace.Name, in CreateInput) (Create, error) {
	name, err := parseWorkspaceName(in.Name)
	if err != nil {
		return Create{}, err
	}
	create, err := c.parseSettings(caller, in.WorkspaceSettings)
	create.Name = name
	return create, err
}

func (c Config) parseSettings(caller workspace.Name, in hatchv1alpha1.WorkspaceSettings) (Create, error) {
	image := in.Image
	if image == ImageDefault {
		image = ""
	}
	if err := c.allowImage(caller, defaultTo(image, c.TemplateImage())); err != nil {
		return Create{}, err
	}
	size, err := c.size(defaultTo(in.Size, c.DefaultSize))
	if err != nil {
		return Create{}, err
	}
	disk := c.Disk
	if in.Disk != "" {
		if disk, err = resource.ParseQuantity(in.Disk); err != nil || disk.Sign() <= 0 {
			return Create{}, fmt.Errorf("%q: %w", in.Disk, ErrInvalidDisk)
		}
	}
	ttl, err := parseTTL(in.TTL)
	if err != nil {
		return Create{}, err
	}
	idleTimeout, err := parseIdleTimeout(in.IdleTimeout)
	if err != nil {
		return Create{}, err
	}
	remote, err := parseRemoteControl(in.RemoteControl)
	if err != nil {
		return Create{}, err
	}
	arch, err := ParseArch(in.Arch)
	if err != nil {
		return Create{}, err
	}
	setup, err := ParseSetup(in.Repo, in.Branch, in.Setup)
	if err != nil {
		return Create{}, err
	}
	egress, err := c.Egress.parseNew(in.Egress)
	if err != nil {
		return Create{}, err
	}
	var sidecars []Sidecar
	if in.Docker {
		sidecars = append(sidecars, Docker)
	}
	if in.Desktop {
		sidecars = append(sidecars, Desktop)
	}
	return Create{Image: image, PullSecret: c.pullSecret(caller, image), Size: size, Disk: disk, TTL: ttl, IdleTimeout: idleTimeout, Arch: arch, Sidecars: sidecars, RemoteControl: remote, Setup: setup, Egress: egress}, nil
}

func (c Config) ParseUpdate(caller workspace.Name, in UpdateInput) (Update, error) {
	name, err := workspace.ParseName(in.Name)
	if err != nil {
		return Update{}, err
	}
	u := Update{Name: name, Image: in.Image, PullSecret: c.pullSecret(caller, in.Image)}
	switch in.Image {
	case "":
	case ImageDefault:
		err = c.allowImage(caller, c.TemplateImage())
	default:
		err = c.allowImage(caller, in.Image)
	}
	if err != nil {
		return Update{}, err
	}
	if in.Size != "" {
		size, err := c.size(in.Size)
		if err != nil {
			return Update{}, err
		}
		u.Size = &size
	}
	if in.TTL != "" {
		if u.TTL, err = parseTTL(in.TTL); err != nil {
			return Update{}, err
		}
		u.SetTTL = true
	}
	if u.IdleTimeout, err = parseIdleTimeout(in.IdleTimeout); err != nil {
		return Update{}, err
	}
	if in.RemoteControl != nil {
		if u.RemoteControl, err = parseRemoteControl(*in.RemoteControl); err != nil {
			return Update{}, err
		}
		u.SetRemoteControl = true
	}
	if u.Egress, err = c.Egress.parse(in.Egress); err != nil {
		return Update{}, err
	}
	return u, nil
}

func (c Config) ParseRequest(in RequestInput) (Request, error) {
	pool, err := workspace.ParseName(in.Pool)
	if err != nil {
		return Request{}, fmt.Errorf("pool: %w", err)
	}
	ttl := c.RequestTTL.Duration
	if in.TTL != "" {
		if ttl, err = parseTTL(in.TTL); err != nil {
			return Request{}, err
		}
	}
	if ttl <= 0 {
		return Request{}, fmt.Errorf("a requested workspace needs a positive ttl: %w", ErrInvalidTTL)
	}
	if ttl > c.MaxRequestTTL.Duration {
		return Request{}, fmt.Errorf("%w: ask for %s or less", ErrTTLTooLong, c.MaxRequestTTL.Duration)
	}
	return Request{Pool: pool, TTL: ttl}, nil
}

func ParseDelete(in DeleteInput) (workspace.Name, error) {
	name, err := workspace.ParseName(in.Name)
	if err != nil {
		return "", err
	}
	if in.Confirm != in.Name {
		return "", fmt.Errorf("workspace %s: %w", name, ErrNotConfirmed)
	}
	return name, nil
}

func parseWorkspaceName(s string) (workspace.Name, error) {
	name, err := workspace.ParseName(s)
	if err != nil {
		return "", err
	}
	if name == workspace.Reserved {
		return "", ErrReserved
	}
	return name, nil
}

func (c Config) allowImage(caller workspace.Name, image string) error {
	if c.builtBy(caller, image) {
		return nil
	}
	for _, allowed := range c.Images.Allowed {
		if image == allowed || !hasTagOrDigest(allowed) && inRepository(image, allowed) {
			return nil
		}
	}
	allowed := slices.Clone(c.Images.Allowed)
	if c.Images.BuildRepository != "" {
		allowed = append(allowed, c.BuildRepositoryOf(caller)+"@sha256:...")
	}
	return fmt.Errorf("%q: %w (allowed: %s)", image, ErrImageNotAllowed, strings.Join(allowed, ", "))
}

// BuildRepositoryOf is where owner's builds are pushed. A registry resolves a
// digest only within the repository it was pushed to, so a digest pinned
// under the caller's own repository is one of the caller's builds.
func (c Config) BuildRepositoryOf(owner workspace.Name) string {
	return c.Images.BuildRepository + "/" + string(owner)
}

func (c Config) builtBy(caller workspace.Name, image string) bool {
	if c.Images.BuildRepository == "" {
		return false
	}
	d, ok := strings.CutPrefix(image, c.BuildRepositoryOf(caller)+"@")
	return ok && digest.MatchString(d)
}

func (c Config) pullSecret(caller workspace.Name, image string) string {
	if c.builtBy(caller, image) {
		return c.Images.PushSecret
	}
	return ""
}

func inRepository(image, repository string) bool {
	rest, ok := strings.CutPrefix(image, repository)
	return ok && len(rest) > 1 && (rest[0] == ':' || rest[0] == '@') && !strings.ContainsAny(rest[1:], "/")
}

func hasTagOrDigest(ref string) bool {
	last := ref[strings.LastIndex(ref, "/")+1:]
	return strings.ContainsAny(last, ":@")
}

func (c Config) size(name string) (Size, error) {
	size, ok := c.Sizes[name]
	if !ok {
		return Size{}, fmt.Errorf("%q: %w (sizes: %s)", name, ErrUnknownSize, strings.Join(c.SizeNames(), ", "))
	}
	return size, nil
}

func parseTTL(s string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	ttl, err := time.ParseDuration(s)
	if err != nil || ttl < 0 {
		return 0, fmt.Errorf("%q: %w", s, ErrInvalidTTL)
	}
	return ttl, nil
}

func parseIdleTimeout(s string) (string, error) {
	if s == "" || s == IdleTimeoutDefault {
		return s, nil
	}
	timeout, err := idle.ParseTimeout(s, 0)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrIdleTimeout, err)
	}
	if timeout > 0 && timeout < minIdleTimeout {
		return "", fmt.Errorf("%w: %q is under %s", ErrIdleTimeout, s, minIdleTimeout)
	}
	return s, nil
}

func defaultTo(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
