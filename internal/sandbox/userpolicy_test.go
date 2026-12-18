package sandbox_test

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func TestTheAPIAddsKeysByTheCRDsPatternAndLength(t *testing.T) {
	data, err := os.ReadFile("../../charts/hatch/crds/hatch.harville.dev_users.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var crd struct {
		Spec struct {
			Versions []struct {
				Schema struct {
					OpenAPIV3Schema struct {
						Properties struct {
							Spec struct {
								Properties struct {
									SSHKeys struct {
										Items struct {
											Pattern   string `json:"pattern"`
											MaxLength int    `json:"maxLength"`
										} `json:"items"`
									} `json:"sshKeys"`
								} `json:"properties"`
							} `json:"spec"`
						} `json:"properties"`
					} `json:"openAPIV3Schema"`
				} `json:"schema"`
			} `json:"versions"`
		} `json:"spec"`
	}
	if err := yaml.Unmarshal(data, &crd); err != nil {
		t.Fatal(err)
	}
	items := crd.Spec.Versions[0].Schema.OpenAPIV3Schema.Properties.Spec.Properties.SSHKeys.Items
	if items.Pattern != workspace.KeyLinePattern {
		t.Errorf("workspace.KeyLinePattern is %q; the CRD's is %q", workspace.KeyLinePattern, items.Pattern)
	}
	if items.MaxLength != workspace.MaxKeyLineLen {
		t.Errorf("workspace.MaxKeyLineLen is %d; the CRD's maxLength is %d", workspace.MaxKeyLineLen, items.MaxLength)
	}
}

func TestTheAPIsUserPolicyKeepsEverySpecFieldButTheKeysTokensAndTemplates(t *testing.T) {
	policy, err := os.ReadFile("../../charts/hatch/templates/workspace-admission.yaml")
	if err != nil {
		t.Fatal(err)
	}
	spec := reflect.TypeFor[hatchv1alpha1.UserSpec]()
	for i := range spec.NumField() {
		name, _, _ := strings.Cut(spec.Field(i).Tag.Get("json"), ",")
		if name == "sshKeys" || name == "computers" || name == "apiTokens" || name == "templates" {
			continue
		}
		if !strings.Contains(string(policy), "oldObject.spec."+name) {
			t.Errorf("the hatch-api-users policy doesn't compare spec.%s, so the hatch API could change it", name)
		}
	}
}
