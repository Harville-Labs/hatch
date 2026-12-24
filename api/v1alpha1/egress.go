package v1alpha1

// Egress is what a workspace may reach outside the cluster.
type Egress struct {
	// Allow lists the only domains the workspace reaches, through hatch's
	// egress proxy.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MaxItems=200
	// +kubebuilder:validation:items:MaxLength=255
	Allow []string `json:"allow,omitzero" jsonschema:"the only domains the workspace reaches: hosts such as api.example.com, or *.example.com for every host under example.com but not example.com itself; empty reaches none"`

	// Unlimited leaves the workspace without an allow list.
	// +optional
	Unlimited bool `json:"unlimited,omitempty" jsonschema:"reach the whole internet directly, without an allow list, where the chart's default would set one; refused when the chart sets a ceiling"`
}
