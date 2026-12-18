package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation/field"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

var (
	ErrUserChanged = errors.New("your User changed while hatch saved it, or Kubernetes refused the change; reload and try again")
	ErrEnvTooLarge = errors.New("your credentials don't fit: a Secret holds at most 1 MiB in all; remove a variable or shorten a value")
)

// SetSSHKeys replaces the User's spec.sshKeys and spec.computers, only if the
// User is still at resourceVersion, so a change made since it was read is
// never lost.
func (c *Client) SetSSHKeys(ctx context.Context, name workspace.Name, resourceVersion string, keys workspace.Keys) (*hatchv1alpha1.User, error) {
	computers := make([]hatchv1alpha1.Computer, 0, len(keys.Computers))
	for _, k := range keys.Computers {
		computers = append(computers, hatchv1alpha1.Computer{
			Name: k.Name, Fingerprint: k.Fingerprint, Origin: k.Origin,
			ConnectedAt: metav1.NewTime(k.ConnectedAt), ExpiresAt: metav1.NewTime(k.ExpiresAt),
		})
	}
	return c.patchUser(ctx, name, "sshKeys", []map[string]any{
		{"op": "test", "path": "/metadata/resourceVersion", "value": resourceVersion},
		{"op": "replace", "path": "/spec/sshKeys", "value": keys.Lines},
		{"op": "add", "path": "/spec/computers", "value": computers},
	})
}

func (c *Client) patchUser(ctx context.Context, name workspace.Name, field string, ops []map[string]any) (*hatchv1alpha1.User, error) {
	patch, err := json.Marshal(ops)
	if err != nil {
		return nil, err
	}
	obj, err := c.userClient.Patch(ctx, string(name), types.JSONPatchType, patch, metav1.PatchOptions{})
	if apierrors.IsInvalid(err) || apierrors.IsConflict(err) {
		return nil, fmt.Errorf("user %s: %w: %s", name, ErrUserChanged, err.Error())
	}
	if err != nil {
		return nil, fmt.Errorf("patch the %s of user %s: %w", field, name, err)
	}
	return decodeUser(obj.UnstructuredContent())
}

// SetTemplates replaces the User's spec.templates, only if the User is still
// at resourceVersion, so a change made since it was read is never lost.
func (c *Client) SetTemplates(ctx context.Context, name workspace.Name, resourceVersion string, templates []hatchv1alpha1.WorkspaceTemplate) (*hatchv1alpha1.User, error) {
	if templates == nil {
		templates = []hatchv1alpha1.WorkspaceTemplate{}
	}
	return c.patchUser(ctx, name, "templates", []map[string]any{
		{"op": "test", "path": "/metadata/resourceVersion", "value": resourceVersion},
		{"op": "add", "path": "/spec/templates", "value": templates},
	})
}

// EnvNames returns the variable names in owner's environment Secret, none
// when it doesn't exist. The API can't read Secrets, so it learns the names
// from the answer to a patch that labels the Secret with its owner.
func (f *Fleet) EnvNames(ctx context.Context, owner workspace.Name) ([]string, error) {
	names, err := f.patchEnv(ctx, owner, nil)
	if apierrors.IsNotFound(err) {
		return []string{}, nil
	}
	return names, err
}

// SetEnv sets one variable in owner's environment Secret, creating the
// Secret if it is missing, and returns the names it then holds.
func (f *Fleet) SetEnv(ctx context.Context, owner workspace.Name, name, value string) ([]string, error) {
	names, err := f.patchEnv(ctx, owner, map[string]any{name: []byte(value)})
	if !apierrors.IsNotFound(err) {
		return names, err
	}
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: control.EnvSecret(owner), Labels: map[string]string{workspace.OwnerLabel: string(owner)}},
		Type:       corev1.SecretTypeOpaque,
		Data:       map[string][]byte{name: []byte(value)},
	}
	created, err := f.secrets.Create(ctx, secret, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		return f.patchEnv(ctx, owner, map[string]any{name: []byte(value)})
	}
	if err != nil {
		return nil, envError(owner, err)
	}
	return keyNames(created), nil
}

// UnsetEnv removes one variable from owner's environment Secret and returns
// the names it then holds.
func (f *Fleet) UnsetEnv(ctx context.Context, owner workspace.Name, name string) ([]string, error) {
	names, err := f.patchEnv(ctx, owner, map[string]any{name: nil})
	if apierrors.IsNotFound(err) {
		return []string{}, nil
	}
	return names, err
}

// patchEnv merge-patches data into owner's environment Secret, labeling it
// with its owner as the hatch-api-secrets admission policy requires. It
// returns the Kubernetes error as is when the Secret doesn't exist.
func (f *Fleet) patchEnv(ctx context.Context, owner workspace.Name, data map[string]any) ([]string, error) {
	body := map[string]any{"metadata": map[string]any{"labels": map[string]string{workspace.OwnerLabel: string(owner)}}}
	if data != nil {
		body["data"] = data
	}
	patch, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	patched, err := f.secrets.Patch(ctx, control.EnvSecret(owner), types.MergePatchType, patch, metav1.PatchOptions{})
	if apierrors.IsNotFound(err) {
		return nil, err
	}
	if err != nil {
		return nil, envError(owner, err)
	}
	return keyNames(patched), nil
}

// envError names a refusal the caller can act on without wrapping the
// Kubernetes error, so the web app shows it as the caller's mistake rather
// than as an outage. An admission refusal is Invalid too, and its message
// holds no Secret data.
func envError(owner workspace.Name, err error) error {
	secret := control.EnvSecret(owner)
	switch {
	case apierrors.IsRequestEntityTooLargeError(err), apierrors.HasStatusCause(err, metav1.CauseType(field.ErrorTypeTooLong)):
		return fmt.Errorf("secret %s: %w", secret, ErrEnvTooLarge)
	case apierrors.IsInvalid(err):
		return fmt.Errorf("Kubernetes refused the change to secret %s; ask your administrator: %s", secret, err.Error()) //nolint:staticcheck // ST1005: Kubernetes is a proper noun
	}
	return fmt.Errorf("write secret %s: %w", secret, err)
}

func keyNames(secret *corev1.Secret) []string {
	names := make([]string, 0, len(secret.Data))
	for name := range secret.Data {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// SetAPITokens replaces the User's spec.apiTokens, only if the User is still
// at resourceVersion.
func (c *Client) SetAPITokens(ctx context.Context, name workspace.Name, resourceVersion string, tokens []workspace.APIToken) (*hatchv1alpha1.User, error) {
	list := make([]hatchv1alpha1.APIToken, 0, len(tokens))
	for _, t := range tokens {
		list = append(list, hatchv1alpha1.APIToken{Name: t.Name, Hash: t.Hash, CreatedAt: metav1.NewTime(t.CreatedAt), ExpiresAt: metav1.NewTime(t.ExpiresAt)})
	}
	patch, err := json.Marshal([]map[string]any{
		{"op": "test", "path": "/metadata/resourceVersion", "value": resourceVersion},
		{"op": "add", "path": "/spec/apiTokens", "value": list},
	})
	if err != nil {
		return nil, err
	}
	obj, err := c.userClient.Patch(ctx, string(name), types.JSONPatchType, patch, metav1.PatchOptions{})
	c.tokens.forget()
	if apierrors.IsInvalid(err) || apierrors.IsConflict(err) {
		return nil, fmt.Errorf("user %s: %w: %s", name, ErrUserChanged, err.Error())
	}
	if err != nil {
		return nil, fmt.Errorf("patch the apiTokens of user %s: %w", name, err)
	}
	return decodeUser(obj.UnstructuredContent())
}

// TokensOf reads a User's API tokens.
func TokensOf(user *hatchv1alpha1.User) []workspace.APIToken {
	tokens := make([]workspace.APIToken, 0, len(user.Spec.APITokens))
	for _, t := range user.Spec.APITokens {
		tokens = append(tokens, workspace.APIToken{Name: t.Name, Hash: t.Hash, CreatedAt: t.CreatedAt.Time, ExpiresAt: t.ExpiresAt.Time})
	}
	return tokens
}

// tokenTTL bounds how long another replica's revocation takes to apply.
const tokenTTL = 5 * time.Second

// tokenCache keeps every User's API tokens for tokenTTL, so a stream of
// tokens costs one list of Users each tokenTTL, not one per request.
type tokenCache struct {
	mu      sync.Mutex
	holders []workspace.TokenHolder
	read    time.Time
}

func (t *tokenCache) forget() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.holders = nil
}

// TokenOwner names the one User holding an unexpired API token with hash.
func (c *Client) TokenOwner(ctx context.Context, hash string, now time.Time) (workspace.Name, error) {
	c.tokens.mu.Lock()
	defer c.tokens.mu.Unlock()
	if c.tokens.holders == nil || time.Since(c.tokens.read) > tokenTTL {
		users, err := c.Users(ctx)
		if err != nil {
			return "", err
		}
		holders := make([]workspace.TokenHolder, 0, len(users))
		for _, u := range users {
			holders = append(holders, workspace.TokenHolder{Name: workspace.Name(u.Name), Tokens: TokensOf(u)})
		}
		c.tokens.holders, c.tokens.read = holders, time.Now()
	}
	name, _, err := workspace.TokenOwner(c.tokens.holders, hash, now)
	return name, err
}
