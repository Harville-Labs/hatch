package login

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	signInDeadline = 15 * time.Minute
	stateDir       = ".local/state/hatch"
	installFailed  = "install-failed"
)

var (
	ErrNoSignIn         = errors.New("hatch can't sign this harness in from the web")
	ErrNotInstallFailed = errors.New("its install hasn't failed, so there is nothing to retry")
)

// HarnessStatus is one harness's sign-in as a workspace sees it: whether its
// login is there, its Remote Control supervisor's state, the link to its
// environment and the name its app shows for this machine, once the
// supervisor found them, the Reason a failed one stopped, and the sign-in
// hatch last started in the workspace, if any.
type HarnessStatus struct {
	Harness              string   `json:"harness"`
	SignedIn             SignedIn `json:"signedIn"`
	RemoteControl        string   `json:"remoteControl,omitempty"`
	RemoteControlURL     string   `json:"remoteControlUrl,omitempty"`
	RemoteControlName    string   `json:"remoteControlName,omitempty"`
	RemoteControlMessage string   `json:"remoteControlMessage,omitempty"`
	Login                *Status  `json:"login,omitempty"`
}

type WorkspaceStatus struct {
	Harnesses []HarnessStatus `json:"harnesses"`
}

// Workspace runs the sign-ins of the harnesses whose Remote Control a
// workspace runs. It reads each login from the workspace itself, so a sign-in
// over SSH counts as one from the web. Busy reports whether a
// harness's agent works, and nil means that none does.
type Workspace struct {
	Home      string
	HomeFS    fs.FS
	Env       fs.FS
	Harnesses []Harness
	States    func() map[string]string
	Busy      func(harness string) bool
	Run       Run
	Command   func(ctx context.Context, args []string) *exec.Cmd
	Wait      time.Duration
	Grace     time.Duration

	mu       sync.Mutex
	sessions map[string]*signIn
}

type signIn struct {
	session *Session
	cancel  context.CancelFunc
}

func (w *Workspace) harness(name string) (Harness, bool) {
	for _, h := range w.Harnesses {
		if h.Name == name {
			return h, true
		}
	}
	return Harness{}, false
}

func (w *Workspace) Status(ctx context.Context) WorkspaceStatus {
	states := map[string]string{}
	if w.States != nil {
		states = w.States()
	}
	out := WorkspaceStatus{Harnesses: make([]HarnessStatus, 0, len(w.Harnesses))}
	for _, h := range w.Harnesses {
		out.Harnesses = append(out.Harnesses, w.status(ctx, h, states[h.Name]))
	}
	return out
}

func (w *Workspace) one(ctx context.Context, h Harness) HarnessStatus {
	return w.status(ctx, h, w.state(h))
}

func (w *Workspace) state(h Harness) string {
	if w.States == nil {
		return ""
	}
	return w.States()[h.Name]
}

func (w *Workspace) status(ctx context.Context, h Harness, rc string) HarnessStatus {
	st := HarnessStatus{Harness: h.Name, SignedIn: h.Check(ctx, w.HomeFS, w.Env, w.Run), RemoteControl: rc}
	switch rc {
	case connected:
		st.RemoteControlURL = w.found(h, "url")
		st.RemoteControlName = w.found(h, "name")
	case failing:
		st.RemoteControlMessage = ParseReason(w.found(h, "reason"))
	}
	w.mu.Lock()
	in := w.sessions[h.Name]
	w.mu.Unlock()
	if in != nil {
		login := in.session.Status()
		if login.State != LoggedIn && st.SignedIn == Yes {
			in.cancel()
			login = Status{State: LoggedIn}
		}
		st.Login = &login
	}
	return st
}

func (w *Workspace) found(h Harness, kind string) string {
	f, err := w.HomeFS.Open(path.Join(stateDir, "remote-control-"+h.Name+"."+kind))
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxURL))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// Start runs h's sign-in afresh, stopping one already waiting.
func (w *Workspace) Start(ctx context.Context, h Harness) (HarnessStatus, error) {
	if h.Login == nil {
		return HarnessStatus{}, fmt.Errorf("%s: %w", h.Name, ErrNoSignIn)
	}
	w.mu.Lock()
	if in := w.sessions[h.Name]; in != nil {
		in.cancel()
	}
	run, cancel := context.WithTimeout(context.Background(), signInDeadline)
	session := NewSession(w.Wait, w.Grace).FindUserCode(h.UserCode)
	if w.sessions == nil {
		w.sessions = map[string]*signIn{}
	}
	w.sessions[h.Name] = &signIn{session: session, cancel: cancel}
	go func() {
		defer cancel()
		session.Run(w.Command(run, h.Login))
	}()
	w.mu.Unlock()
	return w.awaitURL(ctx, h), nil
}

func (w *Workspace) awaitURL(ctx context.Context, h Harness) HarnessStatus {
	deadline := time.After(5 * time.Second)
	for {
		st := w.one(ctx, h)
		if st.Login == nil || st.Login.State != Pending || st.Login.URL != "" {
			return st
		}
		select {
		case <-ctx.Done():
			return st
		case <-deadline:
			return st
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Code gives h's waiting sign-in a code.
func (w *Workspace) Code(h Harness, code string) Status {
	w.mu.Lock()
	in := w.sessions[h.Name]
	w.mu.Unlock()
	if in == nil {
		return Status{State: Pending, Message: errNotWaiting}
	}
	return in.session.Code(code)
}

// Logout stops h's sign-in and Remote Control and removes its login.
func (w *Workspace) Logout(ctx context.Context, h Harness) error {
	w.mu.Lock()
	if in := w.sessions[h.Name]; in != nil {
		in.cancel()
		delete(w.sessions, h.Name)
	}
	w.mu.Unlock()
	var err error
	if h.Logout != nil {
		if _, runErr := w.Run(ctx, h.Logout[0], h.Logout[1:]...); runErr != nil {
			err = fmt.Errorf("%s didn't sign out: %w", h.CLI, runErr)
		}
	} else if h.File == "" {
		return fmt.Errorf("%s: %w", h.Name, ErrNoSignIn)
	}
	if rmErr := h.RemoveLogin(w.Home); rmErr != nil && err != nil {
		err = fmt.Errorf("%w; %w", err, rmErr)
	} else if rmErr != nil {
		err = rmErr
	}
	_, _ = w.Run(ctx, "tmux", "kill-session", "-t", "=remote-control-"+h.Name)
	return err
}

// RetryInstall asks h's supervisor, which gave up installing its CLI, to try
// again, by leaving .local/state/hatch/remote-control-<harness>.retry for it,
// and waits briefly for it to start, so the answer usually shows it did.
func (w *Workspace) RetryInstall(ctx context.Context, h Harness) (HarnessStatus, error) {
	if st := w.one(ctx, h); st.RemoteControl != installFailed {
		return HarnessStatus{}, fmt.Errorf("%s: %w", h.Name, ErrNotInstallFailed)
	}
	if err := os.WriteFile(filepath.Join(w.Home, stateDir, "remote-control-"+h.Name+".retry"), nil, 0o600); err != nil {
		return HarnessStatus{}, fmt.Errorf("%s: couldn't ask its supervisor to retry: %w", h.Name, err)
	}
	deadline := time.After(5 * time.Second)
	for {
		st := w.one(ctx, h)
		if st.RemoteControl != installFailed {
			return st, nil
		}
		select {
		case <-ctx.Done():
			return st, nil
		case <-deadline:
			return st, nil
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Handler serves w to the holder of token: GET / for every harness, and POST
// /{harness}/login, /{harness}/code, /{harness}/logout, /{harness}/install,
// /{harness}/reconnect and /{harness}/pair. A pairing is sent with no-store and never logged.
func (w *Workspace) Handler(token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, w.Status(r.Context()))
	})
	mux.HandleFunc("POST /{harness}/login", w.withHarness(func(rw http.ResponseWriter, r *http.Request, h Harness) {
		st, err := w.Start(r.Context(), h)
		if err != nil {
			http.Error(rw, err.Error(), http.StatusConflict)
			return
		}
		writeJSON(rw, st)
	}))
	mux.HandleFunc("POST /{harness}/code", w.withHarness(func(rw http.ResponseWriter, r *http.Request, h Harness) {
		var in CodeInput
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, MaxCode+64)).Decode(&in); err != nil {
			http.Error(rw, `the body must be {"code": "<code>"}`, http.StatusBadRequest)
			return
		}
		code, err := ParseCode(in.Code)
		if err != nil {
			http.Error(rw, err.Error(), http.StatusBadRequest)
			return
		}
		login := w.Code(h, code)
		st := w.one(r.Context(), h)
		st.Login = &login
		writeJSON(rw, st)
	}))
	mux.HandleFunc("POST /{harness}/logout", w.withHarness(func(rw http.ResponseWriter, r *http.Request, h Harness) {
		if err := w.Logout(r.Context(), h); err != nil {
			http.Error(rw, err.Error(), http.StatusConflict)
			return
		}
		writeJSON(rw, w.one(r.Context(), h))
	}))
	mux.HandleFunc("POST /{harness}/install", w.withHarness(func(rw http.ResponseWriter, r *http.Request, h Harness) {
		st, err := w.RetryInstall(r.Context(), h)
		if err != nil {
			http.Error(rw, err.Error(), http.StatusConflict)
			return
		}
		writeJSON(rw, st)
	}))
	mux.HandleFunc("POST /{harness}/reconnect", w.withHarness(w.handleReconnect))
	mux.HandleFunc("POST /{harness}/pair", w.withHarness(func(rw http.ResponseWriter, r *http.Request, h Harness) {
		p, err := w.Pair(r.Context(), h)
		rw.Header().Set("Cache-Control", "no-store")
		if err != nil {
			http.Error(rw, err.Error(), http.StatusConflict)
			return
		}
		writeJSON(rw, p)
	}))
	return Bearer(token, mux)
}

func (w *Workspace) withHarness(next func(http.ResponseWriter, *http.Request, Harness)) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		h, ok := w.harness(r.PathValue("harness"))
		if !ok {
			http.Error(rw, "this workspace doesn't run Remote Control for that harness", http.StatusNotFound)
			return
		}
		next(rw, r, h)
	}
}

// Bearer serves next only to requests that carry token.
func Bearer(token string, next http.Handler) http.Handler {
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
