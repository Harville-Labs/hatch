package api

import (
	"context"
	"fmt"
	"slices"
	"strings"

	batchv1 "k8s.io/api/batch/v1"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

// ModelServerList is the caller's model servers, without their keys, and how
// the latest check of one went.
type ModelServerList struct {
	Servers []control.ModelServer `json:"servers"`
	Check   *control.ModelCheck   `json:"check,omitempty"`
}

func (s *Service) ModelServers(ctx context.Context, caller workspace.Name) (ModelServerList, error) {
	servers, err := s.modelServers(ctx, caller)
	if err != nil {
		return ModelServerList{}, err
	}
	return s.modelServerList(ctx, caller, servers)
}

// AddModelServer saves a model server, or replaces the one of that name, and
// starts a check of it from a workspace. A replaced server keeps its models
// when its base URL stays the same. The key goes only to the caller's
// environment Secret.
func (s *Service) AddModelServer(ctx context.Context, caller workspace.Name, in control.ModelServerInput) (ModelServerList, error) {
	server, key, err := control.ParseModelServer(in)
	if err != nil {
		return ModelServerList{}, err
	}
	defer s.lock(caller)()
	servers, err := s.modelServers(ctx, caller)
	if err != nil {
		return ModelServerList{}, err
	}
	i := slices.IndexFunc(servers, func(o control.ModelServer) bool { return o.Name == server.Name })
	switch {
	case i >= 0 && servers[i].BaseURL == server.BaseURL:
		server.Models = servers[i].Models
		servers[i] = server
	case i >= 0:
		servers[i] = server
	case len(servers) >= control.MaxModelServers:
		return ModelServerList{}, control.ErrTooManyServers
	default:
		servers = append(servers, server)
		slices.SortFunc(servers, func(a, b control.ModelServer) int { return strings.Compare(a.Name, b.Name) })
	}
	probe, err := s.Config.ModelProbeJob(caller, server)
	if err != nil {
		return ModelServerList{}, err
	}
	var keyValue []byte
	if key != "" {
		keyValue = []byte(key)
	}
	if err := s.saveModelServers(ctx, caller, servers, map[string][]byte{server.KeyEnv(): keyValue}); err != nil {
		return ModelServerList{}, err
	}
	if err := s.startModelProbe(ctx, caller, probe); err != nil {
		return ModelServerList{}, err
	}
	return s.modelServerList(ctx, caller, servers)
}

// SetModelServerModels picks the models OpenCode offers from a server.
func (s *Service) SetModelServerModels(ctx context.Context, caller workspace.Name, name string, in control.ModelsInput) (ModelServerList, error) {
	models, err := control.ParseModelIDs(in.Models)
	if err != nil {
		return ModelServerList{}, err
	}
	defer s.lock(caller)()
	servers, i, err := s.modelServer(ctx, caller, name)
	if err != nil {
		return ModelServerList{}, err
	}
	servers[i].Models = models
	if err := s.saveModelServers(ctx, caller, servers, nil); err != nil {
		return ModelServerList{}, err
	}
	return s.modelServerList(ctx, caller, servers)
}

// CheckModelServer asks a server for its models again, from a workspace.
func (s *Service) CheckModelServer(ctx context.Context, caller workspace.Name, name string) (ModelServerList, error) {
	defer s.lock(caller)()
	servers, i, err := s.modelServer(ctx, caller, name)
	if err != nil {
		return ModelServerList{}, err
	}
	probe, err := s.Config.ModelProbeJob(caller, servers[i])
	if err != nil {
		return ModelServerList{}, err
	}
	if err := s.startModelProbe(ctx, caller, probe); err != nil {
		return ModelServerList{}, err
	}
	return s.modelServerList(ctx, caller, servers)
}

// RemoveModelServer forgets a server and its key.
func (s *Service) RemoveModelServer(ctx context.Context, caller workspace.Name, name string) (ModelServerList, error) {
	defer s.lock(caller)()
	servers, i, err := s.modelServer(ctx, caller, name)
	if err != nil {
		return ModelServerList{}, err
	}
	removed := servers[i]
	servers = slices.Delete(servers, i, i+1)
	if err := s.saveModelServers(ctx, caller, servers, map[string][]byte{removed.KeyEnv(): nil}); err != nil {
		return ModelServerList{}, err
	}
	return s.modelServerList(ctx, caller, servers)
}

func (s *Service) modelServers(ctx context.Context, caller workspace.Name) ([]control.ModelServer, error) {
	record, err := s.Fleet.EnvAnnotation(ctx, caller, control.ModelServersAnnotation)
	if err != nil {
		return nil, err
	}
	return control.ReadModelServers(map[string]string{control.ModelServersAnnotation: record}), nil
}

func (s *Service) modelServer(ctx context.Context, caller workspace.Name, name string) ([]control.ModelServer, int, error) {
	servers, err := s.modelServers(ctx, caller)
	if err != nil {
		return nil, 0, err
	}
	i := slices.IndexFunc(servers, func(o control.ModelServer) bool { return o.Name == name })
	if i < 0 {
		return nil, 0, fmt.Errorf("%q: %w", name, control.ErrNoModelServer)
	}
	return servers, i, nil
}

// saveModelServers records servers and writes their OpenCode config, with
// keys, in one change to the caller's environment Secret.
func (s *Service) saveModelServers(ctx context.Context, caller workspace.Name, servers []control.ModelServer, keys map[string][]byte) error {
	data := map[string][]byte{control.OpenCodeConfigEnv: control.OpenCodeConfig(servers)}
	for name, value := range keys {
		data[name] = value
	}
	record, err := control.ModelServersRecord(servers)
	if err != nil {
		return err
	}
	_, err = s.Fleet.PatchEnv(ctx, caller, map[string]string{control.ModelServersAnnotation: record}, data)
	return err
}

func (s *Service) startModelProbe(ctx context.Context, caller workspace.Name, job *batchv1.Job) error {
	old, err := s.modelProbeJob(ctx, caller)
	if err != nil {
		return err
	}
	if old != nil {
		if err := s.LoginPods.DeleteJob(ctx, old); err != nil {
			return err
		}
	}
	_, err = s.LoginPods.CreateJob(ctx, job)
	return err
}

func (s *Service) modelProbeJob(ctx context.Context, caller workspace.Name) (*batchv1.Job, error) {
	job, err := s.LoginPods.Job(ctx, control.ModelProbeJobName(caller))
	if err != nil || job == nil {
		return nil, err
	}
	if job.Labels[workspace.OwnerLabel] != string(caller) || job.Labels[workspace.ModelProbeLabel] == "" {
		return nil, fmt.Errorf("job %s isn't %s's model probe; ask your hatch administrator to delete it", job.Name, caller)
	}
	return job, nil
}

// modelServerList adds the latest check, while its server is still there.
func (s *Service) modelServerList(ctx context.Context, caller workspace.Name, servers []control.ModelServer) (ModelServerList, error) {
	list := ModelServerList{Servers: servers}
	job, err := s.modelProbeJob(ctx, caller)
	if err != nil || job == nil {
		return list, err
	}
	if !slices.ContainsFunc(servers, func(o control.ModelServer) bool { return o.Name == job.Labels[workspace.ModelProbeLabel] }) {
		return list, nil
	}
	var message string
	if control.JobFinished(job) {
		if message, err = s.LoginPods.Message(ctx, job); err != nil {
			return ModelServerList{}, err
		}
	}
	check := control.ViewModelCheck(job, message)
	list.Check = &check
	return list, nil
}
