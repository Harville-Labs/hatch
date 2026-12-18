package api

import (
	"context"
	"errors"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

var ErrTemplatesNotStored = errors.New("the template was accepted but not kept: the cluster's User CRD predates templates. Ask your administrator to apply the chart's CRDs as docs/operate/upgrading.md says")

func (s *Service) Templates(ctx context.Context, caller workspace.Name, _ struct{}) (control.TemplateList, error) {
	user, err := s.Fleet.User(ctx, caller)
	if err != nil {
		return control.TemplateList{}, err
	}
	return templateList(user), nil
}

// SaveTemplate saves t under its name, replacing a template of that name,
// once it passes every check a create from it would.
func (s *Service) SaveTemplate(ctx context.Context, caller workspace.Name, t hatchv1alpha1.WorkspaceTemplate) (control.TemplateList, error) {
	t, err := s.Config.ParseTemplate(caller, t)
	if err != nil {
		return control.TemplateList{}, err
	}
	list, err := s.changeTemplates(ctx, caller, func(ts []hatchv1alpha1.WorkspaceTemplate) ([]hatchv1alpha1.WorkspaceTemplate, error) {
		return control.SaveTemplate(ts, t)
	})
	if err != nil {
		return control.TemplateList{}, err
	}
	if _, err := control.FindTemplate(list.Templates, t.Name); err != nil {
		return control.TemplateList{}, ErrTemplatesNotStored
	}
	return list, nil
}

func (s *Service) DeleteTemplate(ctx context.Context, caller workspace.Name, in control.TemplateNameInput) (control.TemplateList, error) {
	return s.changeTemplates(ctx, caller, func(ts []hatchv1alpha1.WorkspaceTemplate) ([]hatchv1alpha1.WorkspaceTemplate, error) {
		return control.DeleteTemplate(ts, in.Name)
	})
}

func (s *Service) changeTemplates(ctx context.Context, caller workspace.Name, change func([]hatchv1alpha1.WorkspaceTemplate) ([]hatchv1alpha1.WorkspaceTemplate, error)) (control.TemplateList, error) {
	defer s.lock(caller)()
	user, err := s.Fleet.User(ctx, caller)
	if err != nil {
		return control.TemplateList{}, err
	}
	next, err := change(user.Spec.Templates)
	if err != nil {
		return control.TemplateList{}, err
	}
	saved, err := s.Fleet.SetTemplates(ctx, caller, user.ResourceVersion, next)
	if err != nil {
		return control.TemplateList{}, err
	}
	return templateList(saved), nil
}

// fromTemplate fills the settings in leaves empty from the caller's template
// it names, if it names one.
func (s *Service) fromTemplate(ctx context.Context, caller workspace.Name, in control.CreateInput) (control.CreateInput, error) {
	if in.Template == "" {
		return in, nil
	}
	user, err := s.Fleet.User(ctx, caller)
	if err != nil {
		return control.CreateInput{}, err
	}
	t, err := control.FindTemplate(user.Spec.Templates, in.Template)
	if err != nil {
		return control.CreateInput{}, err
	}
	return control.FromTemplate(in, t.WorkspaceSettings), nil
}

func templateList(user *hatchv1alpha1.User) control.TemplateList {
	if user.Spec.Templates == nil {
		return control.TemplateList{Templates: []hatchv1alpha1.WorkspaceTemplate{}}
	}
	return control.TemplateList{Templates: user.Spec.Templates}
}
