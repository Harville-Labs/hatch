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
	return c.patchUser(ctx, name, "sshKeys", append(unchangedSince(resourceVersion), keyChanges(keys)...))
}

func unchangedSince(resourceVersion string) []map[string]any {
	return []map[string]any{{"op": "test", "path": "/metadata/resourceVersion", "value": resourceVersion}}
}

func keyChanges(keys workspace.Keys) []map[string]any {
	computers := make([]hatchv1alpha1.Computer, 0, len(keys.Computers))
	for _, k := range keys.Computers {
		computers = append(computers, hatchv1alpha1.Computer{
			Name: k.Name, Fingerprint: k.Fingerprint, Origin: k.Origin,
			ConnectedAt: metav1.NewTime(k.ConnectedAt), ExpiresAt: metav1.NewTime(k.ExpiresAt),
		})
	}
	return []map[string]any{
		{"op": "replace", "path": "/spec/sshKeys", "value": keys.Lines},
		{"op": "add", "path": "/spec/computers", "value": computers},
	}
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
	secret, err := f.patchEnv(ctx, owner, nil, nil)
	if apierrors.IsNotFound(err) {
		return []string{}, nil
	}
	return keyNames(secret, err)
}

// EnvAnnotation returns one annotation of owner's environment Secret, ""
// when the Secret or the annotation is missing. It learns it as EnvNames
// learns the names.
func (f *Fleet) EnvAnnotation(ctx context.Context, owner workspace.Name, key string) (string, error) {
	secret, err := f.patchEnv(ctx, owner, nil, nil)
	if apierrors.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return secret.Annotations[key], nil
}

// SetEnv sets one variable in owner's environment Secret, creating the
// Secret if it is missing, and returns the names it then holds.
func (f *Fleet) SetEnv(ctx context.Context, owner workspace.Name, name, value string) ([]string, error) {
	return f.PatchEnv(ctx, owner, nil, map[string][]byte{name: []byte(value)})
}

// PatchEnv sets annotations and variables in owner's environment Secret,
// creating the Secret if it is missing, and returns the names it then holds.
// A nil value removes its variable.
func (f *Fleet) PatchEnv(ctx context.Context, owner workspace.Name, annotations map[string]string, data map[string][]byte) ([]string, error) {
	patch := map[string]any{}
	for name, value := range data {
		if value == nil {
			patch[name] = nil
		} else {
			patch[name] = value
		}
	}
	secret, err := f.patchEnv(ctx, owner, annotations, patch)
	if !apierrors.IsNotFound(err) {
		return keyNames(secret, err)
	}
	created := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: control.EnvSecret(owner), Labels: map[string]string{workspace.OwnerLabel: string(owner)}, Annotations: annotations},
		Type:       corev1.SecretTypeOpaque,
		Data:       map[string][]byte{},
	}
	for name, value := range data {
		if value != nil {
			created.Data[name] = value
		}
	}
	secret, err = f.secrets.Create(ctx, created, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		secret, err = f.patchEnv(ctx, owner, annotations, patch)
		return keyNames(secret, err)
	}
	if err != nil {
		return nil, envError(owner, err)
	}
	return keyNames(secret, nil)
}

// UnsetEnv removes one variable from owner's environment Secret and returns
// the names it then holds.
func (f *Fleet) UnsetEnv(ctx context.Context, owner workspace.Name, name string) ([]string, error) {
	secret, err := f.patchEnv(ctx, owner, nil, map[string]any{name: nil})
	if apierrors.IsNotFound(err) {
		return []string{}, nil
	}
	return keyNames(secret, err)
}

func (f *Fleet) patchEnv(ctx context.Context, owner workspace.Name, annotations map[string]string, data map[string]any) (*corev1.Secret, error) {
	metadata := map[string]any{"labels": map[string]string{workspace.OwnerLabel: string(owner)}}
	if len(annotations) > 0 {
		metadata["annotations"] = annotations
	}
	body := map[string]any{"metadata": metadata}
	if len(data) > 0 {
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
	return patched, nil
}

func envError(owner workspace.Name, err error) error {
	secret := control.EnvSecret(owner)
	switch {
	case apierrors.IsRequestEntityTooLargeError(err), apierrors.HasStatusCause(err, metav1.CauseType(field.ErrorTypeTooLong)):
		return fmt.Errorf("secret %s: %w", secret, ErrEnvTooLarge)
	case apierrors.IsInvalid(err):
		return fmt.Errorf("Kubernetes refused the change to secret %s; ask your administrator: %s", secret, err.Error())
	}
	return fmt.Errorf("write secret %s: %w", secret, err)
}

func keyNames(secret *corev1.Secret, err error) ([]string, error) {
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(secret.Data))
	for name := range secret.Data {
		names = append(names, name)
	}
	slices.Sort(names)
	return names, nil
}

// SetAPITokens replaces the User's spec.apiTokens, only if the User is still
// at resourceVersion.
func (c *Client) SetAPITokens(ctx context.Context, name workspace.Name, resourceVersion string, tokens []workspace.APIToken) (*hatchv1alpha1.User, error) {
	user, err := c.patchUser(ctx, name, "apiTokens", append(unchangedSince(resourceVersion), tokenChange(tokens)))
	c.tokens.forget()
	return user, err
}

// SetTokensAndKeys does what SetAPITokens and SetSSHKeys do, both or neither.
func (c *Client) SetTokensAndKeys(ctx context.Context, name workspace.Name, resourceVersion string, tokens []workspace.APIToken, keys workspace.Keys) (*hatchv1alpha1.User, error) {
	ops := append(unchangedSince(resourceVersion), tokenChange(tokens))
	user, err := c.patchUser(ctx, name, "apiTokens and sshKeys", append(ops, keyChanges(keys)...))
	c.tokens.forget()
	return user, err
}

func tokenChange(tokens []workspace.APIToken) map[string]any {
	list := make([]hatchv1alpha1.APIToken, 0, len(tokens))
	for _, t := range tokens {
		list = append(list, hatchv1alpha1.APIToken{Name: t.Name, Hash: t.Hash, CreatedAt: metav1.NewTime(t.CreatedAt), ExpiresAt: metav1.NewTime(t.ExpiresAt), Scopes: convert[string](t.Scopes)})
	}
	return map[string]any{"op": "add", "path": "/spec/apiTokens", "value": list}
}

// TokensOf reads a User's API tokens.
func TokensOf(user *hatchv1alpha1.User) []workspace.APIToken {
	tokens := make([]workspace.APIToken, 0, len(user.Spec.APITokens))
	for _, t := range user.Spec.APITokens {
		tokens = append(tokens, workspace.APIToken{Name: t.Name, Hash: t.Hash, CreatedAt: t.CreatedAt.Time, ExpiresAt: t.ExpiresAt.Time, Scopes: convert[workspace.Scope](t.Scopes)})
	}
	return tokens
}

func convert[To, From ~string](from []From) []To {
	var to []To
	for _, v := range from {
		to = append(to, To(v))
	}
	return to
}

const tokenTTL = 5 * time.Second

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

// TokenOwner finds the unexpired API token with hash and names the one User
// holding it.
func (c *Client) TokenOwner(ctx context.Context, hash string, now time.Time) (workspace.Name, workspace.APIToken, error) {
	c.tokens.mu.Lock()
	defer c.tokens.mu.Unlock()
	if c.tokens.holders == nil || time.Since(c.tokens.read) > tokenTTL {
		users, err := c.Users(ctx)
		if err != nil {
			return "", workspace.APIToken{}, err
		}
		holders := make([]workspace.TokenHolder, 0, len(users))
		for _, u := range users {
			holders = append(holders, workspace.TokenHolder{Name: workspace.Name(u.Name), Tokens: TokensOf(u)})
		}
		c.tokens.holders, c.tokens.read = holders, time.Now()
	}
	return workspace.TokenOwner(c.tokens.holders, hash, now)
}
