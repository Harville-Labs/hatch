package api

import (
	"context"
	"errors"
	"fmt"
	"slices"

	batchv1 "k8s.io/api/batch/v1"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

var (
	ErrBuildRunning = errors.New("you have a build running already, and builds run one at a time per User; wait for it with build_status")
	ErrNoBuild      = errors.New("no build with that name; finished builds are kept for an hour")
)

type Builds interface {
	Owned(ctx context.Context, owner workspace.Name) ([]batchv1.Job, error)
	All(ctx context.Context) ([]batchv1.Job, error)
	Get(ctx context.Context, name string) (*batchv1.Job, error)
	Create(ctx context.Context, job *batchv1.Job) (*batchv1.Job, error)
	Await(ctx context.Context, name string, done func(*batchv1.Job) bool) error
	Output(ctx context.Context, job *batchv1.Job) (control.BuildOutput, error)
}

// Build starts an image build for the caller and waits for it as long as
// the chart's builds.wait allows.
func (s *Service) Build(ctx context.Context, caller workspace.Name, in control.BuildInput) (control.BuildView, error) {
	b, err := s.Config.ParseBuild(caller, in)
	if err != nil {
		return control.BuildView{}, err
	}
	job, err := s.startBuild(ctx, caller, b)
	if err != nil {
		return control.BuildView{}, err
	}
	return s.awaitBuild(ctx, job)
}

func (s *Service) startBuild(ctx context.Context, caller workspace.Name, b control.Build) (*batchv1.Job, error) {
	defer s.lock(caller)()
	jobs, err := s.Builds.Owned(ctx, caller)
	if err != nil {
		return nil, err
	}
	if i := slices.IndexFunc(jobs, func(j batchv1.Job) bool { return !control.BuildFinished(&j) }); i >= 0 {
		return nil, fmt.Errorf("build %s: %w", jobs[i].Name, ErrBuildRunning)
	}
	return s.Builds.Create(ctx, s.Config.BuildJob(caller, b))
}

func (s *Service) BuildStatus(ctx context.Context, caller workspace.Name, in control.BuildStatusInput) (control.BuildView, error) {
	name, err := workspace.ParseName(in.Build)
	if err != nil {
		return control.BuildView{}, err
	}
	job, err := s.Builds.Get(ctx, string(name))
	if err != nil {
		return control.BuildView{}, err
	}
	if !control.OwnsBuild(job, caller) {
		return control.BuildView{}, fmt.Errorf("build %s: %w", name, ErrNoBuild)
	}
	return s.awaitBuild(ctx, job)
}

func (s *Service) awaitBuild(ctx context.Context, job *batchv1.Job) (control.BuildView, error) {
	wait, cancel := context.WithTimeout(ctx, s.Config.Builds.Wait.Duration)
	defer cancel()
	if err := s.Builds.Await(wait, job.Name, control.BuildFinished); err != nil && (wait.Err() == nil || ctx.Err() != nil) {
		return control.BuildView{}, err
	}
	latest, err := s.Builds.Get(ctx, job.Name)
	if err != nil {
		return control.BuildView{}, err
	}
	if latest == nil {
		return control.BuildView{}, fmt.Errorf("build %s: %w", job.Name, ErrNoBuild)
	}
	out, err := s.Builds.Output(ctx, latest)
	if err != nil {
		return control.BuildView{}, err
	}
	return control.ViewBuild(latest, out), nil
}
