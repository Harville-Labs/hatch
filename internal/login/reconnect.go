package login

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const (
	installing = "installing"
	starting   = "starting"
	connected  = "connected"
	failing    = "failed"
	takeWait   = 10 * time.Second
)

// ErrNotTaken is a reconnect whose supervisor didn't take the request, which
// is withdrawn, so it can't restart the harness later.
var ErrNotTaken = errors.New("its supervisor is still busy starting it and didn't take the request; try again in a minute")

// ReconnectOutcome is what a reconnect did to one harness.
type ReconnectOutcome string

const (
	Reconnecting ReconnectOutcome = "reconnecting"
	// Busy means that its agent works, so nothing was restarted.
	Busy ReconnectOutcome = "busy"
	// NeedsSignIn means that it connects once its owner signs in.
	NeedsSignIn ReconnectOutcome = "needs-sign-in"
	Installing  ReconnectOutcome = "installing"
)

type ReconnectInput struct {
	Force bool `json:"force,omitempty"`
}

// Reconnected is a workspace's answer to POST /{harness}/reconnect.
type Reconnected struct {
	Outcome ReconnectOutcome `json:"outcome"`
}

// ParseReconnected refuses an outcome a workspace can't report.
func ParseReconnected(r Reconnected) (Reconnected, error) {
	if !slices.Contains([]ReconnectOutcome{Reconnecting, Busy, NeedsSignIn, Installing}, r.Outcome) {
		return Reconnected{}, fmt.Errorf("%w: outcome %q", ErrStatus, r.Outcome)
	}
	return r, nil
}

// Reconnect asks h's supervisor to restart its Remote Control session, by
// leaving .local/state/hatch/remote-control-<harness>.reconnect for it, and
// waits until the supervisor takes it. It doesn't restart a harness whose
// agent works unless force is set.
func (w *Workspace) Reconnect(ctx context.Context, h Harness, force bool) (ReconnectOutcome, error) {
	state := w.state(h)
	switch {
	case state == installing:
		return Installing, nil
	case (state == connected || state == starting) && !force && w.Busy != nil && w.Busy(h.Name):
		return Busy, nil
	}
	if err := w.askToReconnect(ctx, h); err != nil {
		return "", fmt.Errorf("%s: %w", h.Name, err)
	}
	if state == installFailed {
		return Installing, nil
	}
	if h.Check(ctx, w.HomeFS, w.Env, w.Run) == No {
		return NeedsSignIn, nil
	}
	return Reconnecting, nil
}

func (w *Workspace) askToReconnect(ctx context.Context, h Harness) error {
	request := filepath.Join(w.Home, stateDir, "remote-control-"+h.Name+".reconnect")
	if err := os.WriteFile(request, nil, 0o600); err != nil {
		return fmt.Errorf("couldn't ask its supervisor to reconnect: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, takeWait)
	defer cancel()
	for {
		if _, err := os.Stat(request); errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		select {
		case <-ctx.Done():
			if err := os.Remove(request); errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return ErrNotTaken
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (w *Workspace) handleReconnect(rw http.ResponseWriter, r *http.Request, h Harness) {
	var in ReconnectInput
	if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 1<<10)).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		http.Error(rw, `the body must be empty or {"force": <true or false>}`, http.StatusBadRequest)
		return
	}
	outcome, err := w.Reconnect(r.Context(), h, in.Force)
	if err != nil {
		http.Error(rw, err.Error(), http.StatusConflict)
		return
	}
	writeJSON(rw, Reconnected{Outcome: outcome})
}
