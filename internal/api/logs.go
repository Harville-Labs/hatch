package api

import (
	"context"
	"time"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const logTimeout = 10 * time.Second

// Logs returns the end of one container's log in the caller's workspace.
func (s *Service) Logs(ctx context.Context, caller workspace.Name, in control.LogsInput) (control.WorkspaceLogs, error) {
	sb, err := s.owned(ctx, caller, in.Name)
	if err != nil {
		return control.WorkspaceLogs{}, err
	}
	l, err := control.ParseLogs(sb, in)
	if err != nil {
		return control.WorkspaceLogs{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, logTimeout)
	defer cancel()
	raw, err := s.Fleet.Logs(ctx, sb, l.LogOptions())
	if err != nil {
		return control.WorkspaceLogs{}, err
	}
	return control.WorkspaceLogs{Container: l.Container, Containers: control.LogSources(sb), Log: string(raw)}, nil
}
