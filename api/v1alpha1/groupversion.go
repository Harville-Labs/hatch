// Package v1alpha1 holds the hatch.harville.dev API types.
// +groupName=hatch.harville.dev
package v1alpha1

import "k8s.io/apimachinery/pkg/runtime/schema"

var GroupVersion = schema.GroupVersion{Group: "hatch.harville.dev", Version: "v1alpha1"}

var UserResource = GroupVersion.WithResource("users")
