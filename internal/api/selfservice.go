package api

import (
	"context"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

// KeyList is the caller's sshKeys.
type KeyList struct {
	Keys []workspace.AuthorizedKey `json:"keys"`
}

type KeyInput struct {
	Key string `json:"key"`
}

// EnvList names the variables in the caller's environment Secret. It never
// holds their values.
type EnvList struct {
	Names []string `json:"names"`
}

type EnvValueInput struct {
	Value string `json:"value"`
}

func (s *Service) Keys(ctx context.Context, caller workspace.Name) (KeyList, error) {
	user, err := s.Fleet.User(ctx, caller)
	if err != nil {
		return KeyList{}, err
	}
	return KeyList{Keys: workspace.DescribeKeys(user.Spec.SSHKeys)}, nil
}

func (s *Service) AddKey(ctx context.Context, caller workspace.Name, in KeyInput) (KeyList, error) {
	return s.changeKeys(ctx, caller, func(lines []string) ([]string, error) { return workspace.AddKey(lines, in.Key) })
}

func (s *Service) RemoveKey(ctx context.Context, caller workspace.Name, fingerprint string) (KeyList, error) {
	return s.changeKeys(ctx, caller, func(lines []string) ([]string, error) { return workspace.RemoveKey(lines, fingerprint) })
}

func (s *Service) changeKeys(ctx context.Context, caller workspace.Name, change func([]string) ([]string, error)) (KeyList, error) {
	defer s.lock(caller)()
	user, err := s.Fleet.User(ctx, caller)
	if err != nil {
		return KeyList{}, err
	}
	next, err := change(user.Spec.SSHKeys)
	if err != nil {
		return KeyList{}, err
	}
	saved, err := s.Fleet.SetSSHKeys(ctx, caller, user.ResourceVersion, next)
	if err != nil {
		return KeyList{}, err
	}
	return KeyList{Keys: workspace.DescribeKeys(saved.Spec.SSHKeys)}, nil
}

func (s *Service) EnvNames(ctx context.Context, caller workspace.Name) (EnvList, error) {
	defer s.lock(caller)()
	return envList(s.Fleet.EnvNames(ctx, caller))
}

func (s *Service) SetEnv(ctx context.Context, caller workspace.Name, name string, in EnvValueInput) (EnvList, error) {
	name, err := control.ParseEnvSet(name, in.Value)
	if err != nil {
		return EnvList{}, err
	}
	defer s.lock(caller)()
	return envList(s.Fleet.SetEnv(ctx, caller, name, in.Value))
}

func (s *Service) UnsetEnv(ctx context.Context, caller workspace.Name, name string) (EnvList, error) {
	name, err := control.ParseEnvName(name)
	if err != nil {
		return EnvList{}, err
	}
	defer s.lock(caller)()
	return envList(s.Fleet.UnsetEnv(ctx, caller, name))
}

func envList(names []string, err error) (EnvList, error) {
	if err != nil {
		return EnvList{}, err
	}
	return EnvList{Names: names}, nil
}
