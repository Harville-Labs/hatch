package control_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
)

func template(name string) hatchv1alpha1.WorkspaceTemplate {
	return hatchv1alpha1.WorkspaceTemplate{Name: name, WorkspaceSettings: hatchv1alpha1.WorkspaceSettings{Size: "large", Repo: "https://github.com/org/app.git"}}
}

func TestATemplateSavesOnlyWhatCreateAccepts(t *testing.T) {
	c := newConfig(t)
	if _, err := c.ParseTemplate("ada", template("app")); err != nil {
		t.Fatalf("a valid template: %v", err)
	}
	bad := template("app")
	bad.Size = "huge"
	if _, err := c.ParseTemplate("ada", bad); !errors.Is(err, control.ErrUnknownSize) {
		t.Errorf("a template with an unknown size: %v, want ErrUnknownSize", err)
	}
	bad = template("app")
	bad.Image = "docker.io/library/alpine:3"
	if _, err := c.ParseTemplate("ada", bad); !errors.Is(err, control.ErrImageNotAllowed) {
		t.Errorf("a template with an image not allowed: %v, want ErrImageNotAllowed", err)
	}
	bad = template("app")
	bad.Repo = "https://token@github.com/org/app.git"
	if _, err := c.ParseTemplate("ada", bad); !errors.Is(err, control.ErrRepoCredentials) {
		t.Errorf("a template with a token in its repo: %v, want ErrRepoCredentials", err)
	}
	if _, err := c.ParseTemplate("ada", template("Not A Label")); err == nil {
		t.Error("a template name that is no DNS label saved")
	}
}

func TestSavingATemplateReplacesItsNameAndKeepsThemSorted(t *testing.T) {
	ts, err := control.SaveTemplate(nil, template("web"))
	if err != nil {
		t.Fatal(err)
	}
	ts, _ = control.SaveTemplate(ts, template("api"))
	small := template("web")
	small.Size = "small"
	ts, _ = control.SaveTemplate(ts, small)
	if len(ts) != 2 || ts[0].Name != "api" || ts[1].Name != "web" || ts[1].Size != "small" {
		t.Fatalf("templates = %+v", ts)
	}
	ts, err = control.DeleteTemplate(ts, "api")
	if err != nil || len(ts) != 1 || ts[0].Name != "web" {
		t.Fatalf("after deleting api: %+v, %v", ts, err)
	}
	if _, err := control.DeleteTemplate(ts, "api"); !errors.Is(err, control.ErrUnknownTemplate) || !strings.Contains(err.Error(), "web") {
		t.Errorf("deleting a missing template: %v, want ErrUnknownTemplate listing web", err)
	}
}

func TestAUserKeepsAtMostMaxTemplates(t *testing.T) {
	var ts []hatchv1alpha1.WorkspaceTemplate
	for i := range control.MaxTemplates {
		next, err := control.SaveTemplate(ts, template("t"+strings.Repeat("x", i)))
		if err != nil {
			t.Fatal(err)
		}
		ts = next
	}
	if _, err := control.SaveTemplate(ts, template("one-more")); !errors.Is(err, control.ErrTooManyTemplates) {
		t.Errorf("template %d: %v, want ErrTooManyTemplates", control.MaxTemplates+1, err)
	}
	if _, err := control.SaveTemplate(ts, template("t")); err != nil {
		t.Errorf("replacing a template at the limit: %v", err)
	}
}

// everySetting sets each field of WorkspaceSettings to a value of its own, so
// a field FromTemplate skips shows up.
func everySetting(text string, flag bool) hatchv1alpha1.WorkspaceSettings {
	var s hatchv1alpha1.WorkspaceSettings
	v := reflect.ValueOf(&s).Elem()
	for i := range v.NumField() {
		f := v.Field(i)
		switch f.Kind() {
		case reflect.String:
			f.SetString(text + "-" + v.Type().Field(i).Name)
		case reflect.Bool:
			f.SetBool(flag)
		case reflect.Slice:
			f.Set(reflect.ValueOf([]string{text}))
		default:
			panic("everySetting doesn't know how to set " + v.Type().Field(i).Name)
		}
	}
	return s
}

func TestACreateFromATemplateTakesEverySettingItLeavesEmpty(t *testing.T) {
	saved := everySetting("saved", true)
	got := control.FromTemplate(control.CreateInput{Name: "dev", Template: "app"}, saved)
	if !reflect.DeepEqual(got, control.CreateInput{Name: "dev", WorkspaceSettings: saved}) {
		t.Errorf("from an empty create: %+v, want every saved setting", got)
	}
	given := everySetting("given", true)
	if got := control.FromTemplate(control.CreateInput{Name: "dev", Template: "app", WorkspaceSettings: given}, saved); !reflect.DeepEqual(got.WorkspaceSettings, given) {
		t.Errorf("from a create that sets everything: %+v, want what it gave", got.WorkspaceSettings)
	}
}
