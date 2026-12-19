package api

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// FollowDefaults saves the chart template's images into every workspace that
// follows hatch's default, and records each workspace's image policy. It
// leaves running pods alone: a sleeping workspace starts on the new images
// when it wakes, and the idler restarts a running one once nobody uses it.
// A workspace changed since it was listed fails with a conflict and is
// retried on the next pass.
func (s *Service) FollowDefaults(ctx context.Context) error {
	workspaces, err := s.Fleet.Workspaces(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for i := range workspaces {
		next, changed := s.Config.Follow(&workspaces[i])
		if !changed {
			continue
		}
		if _, err := s.Fleet.Update(ctx, next); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// RunFollowDefaults calls FollowDefaults now and every interval until ctx ends.
func (s *Service) RunFollowDefaults(ctx context.Context, interval time.Duration, log *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := s.FollowDefaults(ctx); err != nil {
			log.Warn("move workspaces that follow the default image to it", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
