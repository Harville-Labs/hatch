package control_test

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
)

var supervisorArm = regexp.MustCompile(`(?m)^  ([a-z0-9-]+)\)$`)

func TestTheSupervisorRunsExactlyTheHarnessesTheAPIAccepts(t *testing.T) {
	script, err := os.ReadFile("../../images/workspace/remote-control.sh")
	if err != nil {
		t.Fatal(err)
	}
	var arms []string
	for _, m := range supervisorArm.FindAllSubmatch(script, -1) {
		arms = append(arms, string(m[1]))
	}
	accepted := newConfig(t).FormOptions().RemoteControl
	if !slices.Equal(arms, accepted) {
		t.Fatalf("remote-control.sh has case arms %v, the API accepts %v; add or remove the arm in the script or the harness in remote.go", arms, accepted)
	}
}

func TestTheToolSchemasNameEveryHarness(t *testing.T) {
	for _, field := range []reflect.StructField{
		fieldOf(t, reflect.TypeFor[control.CreateInput](), "RemoteControl"),
		fieldOf(t, reflect.TypeFor[control.UpdateInput](), "RemoteControl"),
	} {
		schema := field.Tag.Get("jsonschema")
		for _, h := range newConfig(t).FormOptions().RemoteControl {
			if !strings.Contains(schema, h) {
				t.Errorf("the remoteControl description %q doesn't name %s", schema, h)
			}
		}
	}
}

func fieldOf(t *testing.T, typ reflect.Type, name string) reflect.StructField {
	t.Helper()
	f, ok := typ.FieldByName(name)
	if !ok {
		t.Fatalf("%s has no field %s", typ, name)
	}
	return f
}

func TestEveryNewHarnessIsAcceptedInRegistryOrder(t *testing.T) {
	c := newConfig(t)
	sb := create(t, c, control.CreateInput{Name: "dev", WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Image: "ghcr.io/harville-labs/hatch/workspace:latest", RemoteControl: []string{"opencode", "t3", "claude"}}})
	expectRemoteControl(t, sb, "claude,t3,opencode", "claude t3 opencode")
}

func TestOnlyAHarnessWithASharedLoginIsShareable(t *testing.T) {
	for _, h := range newConfig(t).FormOptions().RemoteControlHarnesses {
		if want := h.Name == string(control.Claude); h.Shareable != want {
			t.Errorf("%s shareable = %v, want %v", h.Name, h.Shareable, want)
		}
	}
}
