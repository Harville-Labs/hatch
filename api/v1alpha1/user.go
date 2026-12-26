package v1alpha1

import (
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// User is a person who may open workspaces. An administrator manages Users,
// and the person may change only their own sshKeys, computers and templates through
// the hatch API; a workspace belongs to the User named in its hatch.harville.dev/owner label.
// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Workspaces",type=integer,JSONPath=`.spec.quota.workspaces`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
// +kubebuilder:validation:XValidation:rule="self.metadata.name.matches('^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$')",message="User name must be a DNS-1123 label (at most 63 lowercase letters, digits or '-') so it fits the hatch.harville.dev/owner label"
type User struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// +required
	Spec UserSpec `json:"spec"`

	// +optional
	Status UserStatus `json:"status,omitempty"`
}

// UserStatus is what the gateway observed of the user. Only the gateway
// writes it, through the status subresource.
type UserStatus struct {
	// KeysLastUsed maps the SHA256 fingerprint of each of the user's keys to
	// when the gateway last let it log in. The gateway records a key at most
	// about once an hour, so a time can be up to an hour old.
	// +optional
	// +kubebuilder:validation:MaxProperties=32
	KeysLastUsed map[string]metav1.Time `json:"keysLastUsed,omitempty"`
}

type UserSpec struct {
	// SSHKeys are the user's public keys, one authorized_keys line each,
	// without options: `<type> <base64> [comment]`.
	// +required
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:items:Pattern=`^(ssh-ed25519|sk-ssh-ed25519@openssh\.com|ecdsa-sha2-nistp(256|384|521)|sk-ecdsa-sha2-nistp256@openssh\.com|ssh-rsa) [A-Za-z0-9+/]+={0,3}( [^\r\n]*)?$`
	// +kubebuilder:validation:items:MaxLength=16384
	SSHKeys []string `json:"sshKeys"`

	// Computers records the keys connect_computer added, one per named
	// computer: where each came from and when it stops working. A key in
	// sshKeys with no entry here never expires.
	// +optional
	// +listType=map
	// +listMapKey=name
	// +kubebuilder:validation:MaxItems=32
	Computers []Computer `json:"computers,omitempty"`

	// APITokens are the tokens the user made on the web app's Account page to
	// call the hatch API's HTTPS endpoint as themselves without signing in,
	// such as from an orchestrator bot. Only each token's SHA-256 hash is
	// kept.
	// +optional
	// +listType=map
	// +listMapKey=name
	// +kubebuilder:validation:MaxItems=20
	APITokens []APIToken `json:"apiTokens,omitempty"`

	// Quota limits what the user's workspaces may claim in total. The MCP
	// server enforces it when it creates or changes a workspace.
	// +required
	Quota Quota `json:"quota"`

	// OIDC is the OpenID Connect identity whose tokens act as this user on
	// the hatch API's HTTPS endpoint. Without it, the user reaches the API
	// over SSH only.
	// +optional
	OIDC *OIDCIdentity `json:"oidc,omitempty"`

	// Templates are the user's saved workspace settings, from which
	// create_workspace and the web app make new workspaces by name. The user
	// saves and deletes them through the hatch API.
	// +optional
	// +listType=map
	// +listMapKey=name
	// +kubebuilder:validation:MaxItems=32
	Templates []WorkspaceTemplate `json:"templates,omitempty"`
}

// Computer is one computer the user connected with its own key.
type Computer struct {
	// Name is the computer's name, as the agent that connected it gave it.
	// +required
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`
	Name string `json:"name"`

	// Fingerprint is the SHA256 fingerprint of its key in sshKeys.
	// +required
	// +kubebuilder:validation:Pattern=`^SHA256:[A-Za-z0-9+/]{43}$`
	Fingerprint string `json:"fingerprint"`

	// Origin is what connected it: the MCP client's name and version, and
	// the workspace it called from, if any.
	// +required
	// +kubebuilder:validation:MaxLength=256
	Origin string `json:"origin"`

	// ConnectedAt is when the key was added or last renewed.
	// +required
	ConnectedAt metav1.Time `json:"connectedAt"`

	// ExpiresAt is when the gateway stops accepting the key.
	// +required
	ExpiresAt metav1.Time `json:"expiresAt"`
}

// APIToken is one API token the user made. The token itself is shown once
// and never stored.
type APIToken struct {
	// Name is what the user called the token.
	// +required
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9][A-Za-z0-9._ -]{0,62}$`
	Name string `json:"name"`

	// Hash is the hex SHA-256 of the token.
	// +required
	// +kubebuilder:validation:Pattern=`^[0-9a-f]{64}$`
	Hash string `json:"hash"`

	// CreatedAt is when the user made it.
	// +required
	CreatedAt metav1.Time `json:"createdAt"`

	// ExpiresAt is when the API stops accepting it.
	// +required
	ExpiresAt metav1.Time `json:"expiresAt"`

	// Scopes are what an app the user connected may do with the token, on
	// /api/v1 only. A token without scopes is one the user made, and does
	// what the user can.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MaxItems=20
	Scopes []string `json:"scopes,omitempty"`
}

// OIDCIdentity names one account at one OpenID Connect provider by its
// issuer and subject, the pair the provider guarantees never to reassign.
type OIDCIdentity struct {
	// Issuer is the provider's issuer URL, exactly as tokens carry it in
	// their iss claim.
	// +required
	// +kubebuilder:validation:MaxLength=2048
	// +kubebuilder:validation:Pattern=`^https?://[^\s]+$`
	Issuer string `json:"issuer"`

	// Subject is the account's sub claim at that issuer.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=255
	Subject string `json:"subject"`
}

type Quota struct {
	// Workspaces is how many workspaces the user may own.
	// +required
	// +kubebuilder:validation:Minimum=0
	Workspaces int32 `json:"workspaces"`

	// CPU is the total CPU limit across the user's workspaces.
	// +required
	CPU resource.Quantity `json:"cpu"`

	// Memory is the total memory limit across the user's workspaces.
	// +required
	Memory resource.Quantity `json:"memory"`

	// Storage is the total size of the user's workspace volumes.
	// +required
	Storage resource.Quantity `json:"storage"`

	// GPU is how many GPUs the user's workspaces may have in total. Without
	// it, the user may have none.
	// +optional
	// +kubebuilder:validation:Minimum=0
	GPU int32 `json:"gpu,omitempty"`
}
