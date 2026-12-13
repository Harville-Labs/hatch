package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/tg123/sshpiper/libplugin"
	"golang.org/x/crypto/ssh"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

const recordTimeout = 10 * time.Second

// uses remembers when this gateway last recorded each User's key, so a login
// within workspace.UseInterval of it neither reads nor writes the User.
type uses struct {
	mu sync.Mutex
	at map[string]time.Time
}

func (u *uses) due(key string, now time.Time) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.at == nil {
		u.at = make(map[string]time.Time)
	}
	if !workspace.UseDue(u.at[key], now) {
		return false
	}
	u.at[key] = now
	return true
}

func (u *uses) forget(key string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.at, key)
}

// prune forgets the keys that are due again anyway.
func (u *uses) prune(now time.Time) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for key, at := range u.at {
		if workspace.UseDue(at, now) {
			delete(u.at, key)
		}
	}
}

func (g *Gateway) now() time.Time {
	if g.Clock != nil {
		return g.Clock()
	}
	return time.Now()
}

// started records that the key of a connection whose pipe just started
// logged in. It writes in the background so the pipe never waits on it.
func (g *Gateway) started(conn libplugin.ConnMetadata) {
	login, ok := g.sessions.start(conn.UniqueID())
	if !ok {
		return
	}
	owner, ok := login.KeyOwner()
	if !ok {
		return
	}
	fingerprint := ssh.FingerprintSHA256(login.Key)
	key := string(owner) + "\x00" + fingerprint
	now := g.now()
	if !g.uses.due(key, now) {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), recordTimeout)
		defer cancel()
		if err := g.Sandboxes.RecordUse(ctx, owner, fingerprint, now); err != nil {
			g.uses.forget(key)
			slog.Warn("couldn't record when a key last logged in", "user", owner, "err", err)
		}
	}()
}

// EndRevoked closes every open session whose key can no longer log in as it
// did: removed, expired, or moved to someone else.
func (g *Gateway) EndRevoked(ctx context.Context) error {
	open := g.sessions.snapshot()
	if len(open) == 0 {
		return nil
	}
	grants, err := g.Sandboxes.Grants(ctx)
	if err != nil {
		return fmt.Errorf("read who may log in: %w", err)
	}
	var errs []error
	for id, login := range open {
		if grants.Allows(login) {
			continue
		}
		if _, err := g.Admin.KillSession(ctx, id); err != nil {
			errs = append(errs, fmt.Errorf("end session %s: %w", id, err))
			continue
		}
		g.sessions.end(id)
		slog.Info("ended a session whose key can no longer log in", "session", id, "login", login.Login, "as", login.As)
	}
	return errors.Join(errs...)
}

// WatchSessions runs EndRevoked every interval until ctx ends.
func (g *Gateway) WatchSessions(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		g.uses.prune(g.now())
		if err := g.EndRevoked(ctx); err != nil {
			slog.Warn("couldn't end sessions whose key was revoked; trying again next round", "err", err)
		}
	}
}
