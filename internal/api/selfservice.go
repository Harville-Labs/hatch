package api

import (
	"context"
	"slices"
	"strings"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

// KeyList is the caller's sshKeys.
type KeyList struct {
	Keys []Key `json:"keys"`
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
	return s.keyList(user), nil
}

func (s *Service) AddKey(ctx context.Context, caller workspace.Name, in KeyInput) (KeyList, error) {
	return s.changeKeys(ctx, caller, func(k workspace.Keys) (workspace.Keys, error) { return k.Add(in.Key) })
}

func (s *Service) RemoveKey(ctx context.Context, caller workspace.Name, fingerprint string) (KeyList, error) {
	return s.changeKeys(ctx, caller, func(k workspace.Keys) (workspace.Keys, error) { return k.Remove(fingerprint) })
}

func (s *Service) changeKeys(ctx context.Context, caller workspace.Name, change func(workspace.Keys) (workspace.Keys, error)) (KeyList, error) {
	return s.changeKeysOf(ctx, caller, func(_ *hatchv1alpha1.User, k workspace.Keys) (workspace.Keys, error) { return change(k) })
}

func (s *Service) changeKeysOf(ctx context.Context, caller workspace.Name, change func(*hatchv1alpha1.User, workspace.Keys) (workspace.Keys, error)) (KeyList, error) {
	defer s.lock(caller)()
	user, err := s.Fleet.User(ctx, caller)
	if err != nil {
		return KeyList{}, err
	}
	next, err := change(user, sandbox.KeysOf(user))
	if err != nil {
		return KeyList{}, err
	}
	saved, err := s.Fleet.SetSSHKeys(ctx, caller, user.ResourceVersion, next)
	if err != nil {
		return KeyList{}, err
	}
	return s.keyList(saved), nil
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
	return EnvList{Names: slices.DeleteFunc(names, func(n string) bool { return strings.HasPrefix(n, "HATCH_") })}, nil
}
