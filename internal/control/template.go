package control

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const MaxTemplates = 32

var (
	ErrUnknownTemplate  = errors.New("you have no template of that name")
	ErrTooManyTemplates = fmt.Errorf("you have %d templates, the most hatch keeps for a User; delete one first", MaxTemplates)
)

type TemplateNameInput struct {
	Name string `json:"name" jsonschema:"template name"`
}

// TemplateList is what the template tools answer: every template the caller
// has, by name.
type TemplateList struct {
	Templates []hatchv1alpha1.WorkspaceTemplate `json:"templates"`
}

// ParseTemplate checks a template to save with the same rules a create
// follows, so any template that saves also creates.
func (c Config) ParseTemplate(caller workspace.Name, t hatchv1alpha1.WorkspaceTemplate) (hatchv1alpha1.WorkspaceTemplate, error) {
	if _, err := workspace.ParseName(t.Name); err != nil {
		return hatchv1alpha1.WorkspaceTemplate{}, fmt.Errorf("template name: %w", err)
	}
	if _, err := c.parseSettings(caller, t.WorkspaceSettings); err != nil {
		return hatchv1alpha1.WorkspaceTemplate{}, fmt.Errorf("template %s: %w", t.Name, err)
	}
	return t, nil
}

// SaveTemplate returns templates with t added, or in place of the one of the
// same name, sorted by name.
func SaveTemplate(templates []hatchv1alpha1.WorkspaceTemplate, t hatchv1alpha1.WorkspaceTemplate) ([]hatchv1alpha1.WorkspaceTemplate, error) {
	next := slices.DeleteFunc(slices.Clone(templates), func(o hatchv1alpha1.WorkspaceTemplate) bool { return o.Name == t.Name })
	if len(next) >= MaxTemplates {
		return nil, ErrTooManyTemplates
	}
	next = append(next, t)
	slices.SortFunc(next, func(a, b hatchv1alpha1.WorkspaceTemplate) int { return strings.Compare(a.Name, b.Name) })
	return next, nil
}

// DeleteTemplate returns templates without the one named name.
func DeleteTemplate(templates []hatchv1alpha1.WorkspaceTemplate, name string) ([]hatchv1alpha1.WorkspaceTemplate, error) {
	if _, err := FindTemplate(templates, name); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(templates), func(t hatchv1alpha1.WorkspaceTemplate) bool { return t.Name == name }), nil
}

func FindTemplate(templates []hatchv1alpha1.WorkspaceTemplate, name string) (hatchv1alpha1.WorkspaceTemplate, error) {
	i := slices.IndexFunc(templates, func(t hatchv1alpha1.WorkspaceTemplate) bool { return t.Name == name })
	if i < 0 {
		names := make([]string, len(templates))
		for j, t := range templates {
			names[j] = t.Name
		}
		return hatchv1alpha1.WorkspaceTemplate{}, fmt.Errorf("template %q: %w (templates: %s)", name, ErrUnknownTemplate, strings.Join(names, ", "))
	}
	return templates[i], nil
}

// FromTemplate fills each setting in leaves empty from saved. It walks every
// field of WorkspaceSettings, so a setting added to create is one a template
// saves and fills without a change here.
func FromTemplate(in CreateInput, saved hatchv1alpha1.WorkspaceSettings) CreateInput {
	out := in
	settings := reflect.ValueOf(&out.WorkspaceSettings).Elem()
	from := reflect.ValueOf(saved)
	for i := range settings.NumField() {
		if settings.Field(i).IsZero() {
			settings.Field(i).Set(from.Field(i))
		}
	}
	out.Template = ""
	return out
}
