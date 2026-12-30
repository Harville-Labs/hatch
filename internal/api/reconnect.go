package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sync"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

var (
	ErrNoReconnect = errors.New("its image is older than Reconnect: put it to sleep and wake it once, which connects it again on hatch's current image. If it is pinned to an image, pick the default one in the edit form first")
	ErrExpired     = errors.New("its time limit ended, so nothing in it runs; give it a new one in the edit form, which starts it again")
	errNoRoute     = errors.New("it has no such route")
)

// ReconnectInput names the harness to reconnect, or none for all of them.
// Force restarts one whose agent works.
type ReconnectInput struct {
	Harness string `json:"harness,omitempty"`
	Force   bool   `json:"force,omitempty"`
}

const (
	// waking is a harness of a workspace that slept: it connects as it starts.
	waking login.ReconnectOutcome = "waking"
	// starting is a harness of a workspace that was starting already.
	starting login.ReconnectOutcome = "starting"
	failed   login.ReconnectOutcome = "failed"
)

// HarnessReconnect is what a reconnect did to one harness: an outcome its
// workspace reports, or waking, starting, or failed, which Message explains.
type HarnessReconnect struct {
	Harness string                 `json:"harness"`
	Outcome login.ReconnectOutcome `json:"outcome"`
	Message string                 `json:"message,omitempty"`
}

type Reconnected struct {
	Harnesses []HarnessReconnect `json:"harnesses"`
}

// Reconnect connects the Remote Control harnesses of the caller's workspace
// again, or only in.Harness. It wakes a workspace that sleeps, and restarts
// each harness's session in one that runs, except where an agent works and
// force isn't set.
func (s *Service) Reconnect(ctx context.Context, caller workspace.Name, name control.NameInput, in ReconnectInput) (Reconnected, error) {
	sb, err := s.owned(ctx, caller, name.Name)
	if err != nil {
		return Reconnected{}, err
	}
	harnesses := control.RemoteControlOf(sb)
	if in.Harness != "" {
		if !slices.Contains(harnesses, in.Harness) {
			return Reconnected{}, fmt.Errorf("workspace %s, harness %q: %w", sb.Name, in.Harness, ErrNoRemoteControl)
		}
		harnesses = []string{in.Harness}
	}
	if len(harnesses) == 0 {
		return Reconnected{}, fmt.Errorf("workspace %s: %w", sb.Name, ErrNoRemoteControl)
	}
	state := control.State(sb)
	switch state {
	case control.StateExpired:
		return Reconnected{}, fmt.Errorf("workspace %s: %w", sb.Name, ErrExpired)
	case control.StateSuspended:
		if _, err := s.Wake(ctx, caller, name); err != nil {
			return Reconnected{}, err
		}
		return allOf(harnesses, waking), nil
	}
	t, err := s.signInTarget(ctx, caller, name.Name)
	if errors.Is(err, ErrSignInStarting) {
		return allOf(harnesses, starting), nil
	}
	if err != nil {
		return Reconnected{}, err
	}
	return s.reconnectEach(ctx, t, harnesses, in.Force, state == control.StateStarting)
}

func allOf(harnesses []string, outcome login.ReconnectOutcome) Reconnected {
	out := Reconnected{Harnesses: make([]HarnessReconnect, 0, len(harnesses))}
	for _, h := range harnesses {
		out.Harnesses = append(out.Harnesses, HarnessReconnect{Harness: h, Outcome: outcome})
	}
	return out
}

func (s *Service) reconnectEach(ctx context.Context, t signInTarget, harnesses []string, force, booting bool) (Reconnected, error) {
	out := allOf(harnesses, failed)
	errs := make([]error, len(harnesses))
	var asks sync.WaitGroup
	for i, h := range harnesses {
		asks.Go(func() {
			r, err := s.SignInAgent.Reconnect(ctx, t.addr, t.token, h, force)
			switch {
			case err == nil:
				out.Harnesses[i].Outcome = r.Outcome
			case booting && errors.Is(err, errNoAnswer):
				out.Harnesses[i].Outcome = starting
			default:
				errs[i], out.Harnesses[i].Message = err, err.Error()
			}
		})
	}
	asks.Wait()
	if slices.ContainsFunc(errs, func(err error) bool { return errors.Is(err, errNoRoute) }) {
		return Reconnected{}, fmt.Errorf("workspace %s: %w", t.sb.Name, ErrNoReconnect)
	}
	return out, nil
}

func (s *webServer) reconnect(w http.ResponseWriter, r *http.Request, user workspace.Name) {
	var in ReconnectInput
	r.Body = http.MaxBytesReader(w, r.Body, 1<<10)
	if err := decode(r, &in); err != nil && !errors.Is(err, io.EOF) {
		writeJSONError(w, http.StatusBadRequest, `the body must be empty or {"harness": "<harness, or none for all>", "force": <true or false>}`)
		return
	}
	out, err := s.service.Reconnect(r.Context(), user, control.NameInput{Name: r.PathValue("name")}, in)
	s.respond(w, http.StatusOK, out, err)
}
