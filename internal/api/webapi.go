package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

// Session is what the web app learns about the signed-in User.
type Session struct {
	User    string              `json:"user"`
	Quota   control.QuotaReport `json:"quota"`
	Options control.FormOptions `json:"options"`
	MCPURL  string              `json:"mcpUrl"`
	// Operator is true for a User in the chart's api.operators.
	Operator bool `json:"operator"`
}

type webHandler func(w http.ResponseWriter, r *http.Request, user workspace.Name)

func (s *webServer) routes(mux *http.ServeMux) {
	mux.Handle("GET /api/session", s.authed(s.session))
	mux.Handle("GET /api/workspaces", s.authedCI(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		views, err := s.service.List(r.Context(), user)
		s.respond(w, http.StatusOK, WorkspaceList{Workspaces: views}, err)
	}))
	mux.Handle("GET /api/workspaces/{name}", s.authedCI(s.byName(s.service.Get)))
	mux.Handle("POST /api/workspaces", s.authedCI(s.create))
	mux.Handle("PATCH /api/workspaces/{name}", s.authedCI(s.update))
	mux.Handle("POST /api/workspaces/{name}/wake", s.authedCI(s.byName(s.service.Wake)))
	mux.Handle("POST /api/workspaces/{name}/sleep", s.authedCI(s.byName(s.service.Sleep)))
	mux.Handle("DELETE /api/workspaces/{name}", s.authedCI(s.delete))
	mux.Handle("GET /api/workspaces/{name}/logs", s.authedCI(s.logs))
	mux.Handle("GET /api/workspaces/{name}/wait", s.authedCI(s.wait))
	mux.Handle("GET /api/workspaces/{name}/desktop", s.authed(s.desktopStream))
	mux.Handle("GET /api/templates", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		list, err := s.service.Templates(r.Context(), user, struct{}{})
		s.respond(w, http.StatusOK, list, err)
	}))
	mux.Handle("PUT /api/templates/{name}", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		var in hatchv1alpha1.WorkspaceSettings
		if err := decode(r, &in); err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("the body must be a JSON object with any of create's settings: image, size, disk, ttl, docker, desktop, arch, remoteControl, repo, branch and setup: %v", err))
			return
		}
		list, err := s.service.SaveTemplate(r.Context(), user, hatchv1alpha1.WorkspaceTemplate{Name: r.PathValue("name"), WorkspaceSettings: in})
		s.respond(w, http.StatusOK, list, err)
	}))
	mux.Handle("DELETE /api/templates/{name}", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		list, err := s.service.DeleteTemplate(r.Context(), user, control.TemplateNameInput{Name: r.PathValue("name")})
		s.respond(w, http.StatusOK, list, err)
	}))
	mux.Handle("GET /api/keys", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		keys, err := s.service.Keys(r.Context(), user)
		s.respond(w, http.StatusOK, keys, err)
	}))
	mux.Handle("POST /api/keys", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		var in KeyInput
		if err := decode(r, &in); err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf(`the body must be {"key": "<one authorized_keys line>"}: %v`, err))
			return
		}
		keys, err := s.service.AddKey(r.Context(), user, in)
		s.respond(w, http.StatusCreated, keys, err)
	}))
	mux.Handle("DELETE /api/keys/{fingerprint}", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		keys, err := s.service.RemoveKey(r.Context(), user, r.PathValue("fingerprint"))
		s.respond(w, http.StatusOK, keys, err)
	}))
	mux.Handle("GET /api/env", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		names, err := s.service.EnvNames(r.Context(), user)
		s.respond(w, http.StatusOK, names, err)
	}))
	mux.Handle("PUT /api/env/{name}", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		var in EnvValueInput
		if err := decode(r, &in); err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf(`the body must be {"value": "<the variable's value>"}: %v`, err))
			return
		}
		names, err := s.service.SetEnv(r.Context(), user, r.PathValue("name"), in)
		s.respond(w, http.StatusOK, names, err)
	}))
	mux.Handle("DELETE /api/env/{name}", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		names, err := s.service.UnsetEnv(r.Context(), user, r.PathValue("name"))
		s.respond(w, http.StatusOK, names, err)
	}))
	mux.Handle("GET /api/logins", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		logins, err := s.service.Logins(r.Context(), user)
		s.respond(w, http.StatusOK, logins, err)
	}))
	mux.Handle("POST /api/logins/{harness}", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		var in LoginStartInput
		r.Body = http.MaxBytesReader(w, r.Body, 1<<10)
		if err := decode(r, &in); err != nil && !errors.Is(err, io.EOF) {
			writeJSONError(w, http.StatusBadRequest, `the body must be empty or {"host": "<hostname>"}`)
			return
		}
		view, err := s.service.StartLogin(r.Context(), user, r.PathValue("harness"), in)
		s.respond(w, http.StatusCreated, view, err)
	}))
	mux.Handle("POST /api/logins/{harness}/code", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		var in LoginCodeInput
		r.Body = http.MaxBytesReader(w, r.Body, login.MaxCode)
		if err := decode(r, &in); err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf(`the body must be {"code": "<the code the sign-in page showed>"}, at most %d KiB`, login.MaxCode>>10))
			return
		}
		view, err := s.service.SendLoginCode(r.Context(), user, r.PathValue("harness"), in)
		s.respond(w, http.StatusOK, view, err)
	}))
	mux.Handle("DELETE /api/logins/{harness}", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		view, err := s.service.Logout(r.Context(), user, r.PathValue("harness"))
		s.respond(w, http.StatusOK, view, err)
	}))
	s.signInRoutes(mux)
	s.tokenRoutes(mux)
	s.taskRoutes(mux)
	s.modelServerRoutes(mux)
	s.operatorRoutes(mux)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSONError(w, http.StatusNotFound, fmt.Sprintf("no route %s %s", r.Method, r.URL.Path))
	})
}

// authed runs h as the caller a bearer token names, or else the session
// cookie's User. A request with a token is never judged by its cookie. A CI
// job's token is refused.
func (s *webServer) authed(h webHandler) http.Handler {
	return s.authedAs(false, h)
}

// authedCI is authed that also runs h for a CI job's token.
func (s *webServer) authedCI(h webHandler) http.Handler {
	return s.authedAs(true, h)
}

func (s *webServer) authedAs(allowCI bool, h webHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, err := s.caller(w, r, allowCI)
		switch {
		case errors.Is(err, errCIRoute):
			writeJSONError(w, http.StatusForbidden, err.Error())
		case errors.Is(err, errNoSession):
			s.log.Debug("refused a web session", "err", err)
			writeJSONError(w, http.StatusUnauthorized, "sign in at /auth/login, or send a bearer token from the issuer /mcp trusts")
		case err != nil:
			s.log.Error("couldn't check a web session", "err", err)
			writeJSONError(w, http.StatusInternalServerError, "the hatch API couldn't check your session; try again later")
		default:
			h(w, r, user)
		}
	})
}

func (s *webServer) caller(w http.ResponseWriter, r *http.Request, allowCI bool) (workspace.Name, error) {
	header := r.Header.Get("Authorization")
	if header == "" {
		return s.user(w, r)
	}
	scheme, raw, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", fmt.Errorf("%w: the Authorization header isn't Bearer <token>", errNoSession)
	}
	raw = strings.TrimSpace(raw)
	if v := s.web.CI.verifier(raw); v != nil {
		return s.ciCaller(r, v, raw, allowCI)
	}
	user, _, err := s.service.bearerCaller(r.Context(), s.bearer, raw)
	if err != nil {
		s.service.Metrics.refusedToken(err)
	}
	return user, sessionError(err)
}

// ciCaller maps a CI job's token to its User, and logs every request it
// makes, allowed or not, with the job's repository and run.
func (s *webServer) ciCaller(r *http.Request, v *OIDCVerifier, raw string, allowed bool) (workspace.Name, error) {
	user, job, err := s.web.CI.identify(r.Context(), v, raw)
	if err != nil {
		s.service.Metrics.refusedToken(err)
		s.log.Debug("refused a CI token", append([]any{"err", err}, job...)...)
		return "", sessionError(err)
	}
	attrs := append([]any{"audit", true, "user", string(user), "method", r.Method, "path", r.URL.Path}, job...)
	if !allowed {
		s.log.Info("refused a CI request", attrs...)
		return "", errCIRoute
	}
	s.log.Info("CI request", attrs...)
	return user, nil
}

func (s *webServer) session(w http.ResponseWriter, r *http.Request, user workspace.Name) {
	quota, err := s.service.Quota(r.Context(), user, struct{}{})
	s.respond(w, http.StatusOK, Session{User: string(user), Quota: quota, Options: s.service.Config.FormOptions(), MCPURL: s.mcpURL, Operator: s.service.Config.Operator(user)}, err)
}

func (s *webServer) byName(op func(context.Context, workspace.Name, control.NameInput) (control.Workspace, error)) webHandler {
	return func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		view, err := op(r.Context(), user, control.NameInput{Name: r.PathValue("name")})
		s.respond(w, http.StatusOK, view, err)
	}
}

func (s *webServer) create(w http.ResponseWriter, r *http.Request, user workspace.Name) {
	var in control.CreateInput
	if err := decode(r, &in); err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("the body must be a JSON object with any of name, template, image, size, disk, ttl, docker, desktop, arch, remoteControl, repo, branch and setup: %v", err))
		return
	}
	view, err := s.service.Create(r.Context(), user, in)
	s.respond(w, http.StatusCreated, view, err)
}

func (s *webServer) delete(w http.ResponseWriter, r *http.Request, user workspace.Name) {
	in := control.DeleteInput{Name: r.PathValue("name"), Confirm: r.URL.Query().Get("confirm")}
	err := s.service.Delete(r.Context(), workspace.Caller{User: user}, in)
	s.respond(w, http.StatusOK, Deleted{Deleted: in.Name}, err)
}

func (s *webServer) update(w http.ResponseWriter, r *http.Request, user workspace.Name) {
	var in control.UpdateInput
	if err := decode(r, &in); err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("the body must be a JSON object with any of image, size and ttl: %v", err))
		return
	}
	in.Name = r.PathValue("name")
	view, err := s.service.Update(r.Context(), user, in)
	s.respond(w, http.StatusOK, view, err)
}

func (s *webServer) logs(w http.ResponseWriter, r *http.Request, user workspace.Name) {
	q := r.URL.Query()
	in := control.LogsInput{Name: r.PathValue("name"), Container: q.Get("container")}
	if raw := q.Get("lines"); raw != "" {
		lines, err := strconv.Atoi(raw)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("lines must be a whole number, at most %d", control.MaxLogLines))
			return
		}
		in.Lines = lines
	}
	logs, err := s.service.Logs(r.Context(), user, in)
	s.respond(w, http.StatusOK, logs, err)
}

func (s *webServer) wait(w http.ResponseWriter, r *http.Request, user workspace.Name) {
	waited, err := s.service.Wait(r.Context(), user, WaitInput{Name: r.PathValue("name"), Timeout: r.URL.Query().Get("timeout")})
	s.respond(w, http.StatusOK, waited, err)
}

func decode(r *http.Request, v any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	return d.Decode(v)
}

// respond writes v, or the error a Service method returned: 404 for a
// workspace, key, login, template or model server the caller doesn't have, 403 for a caller who isn't
// an operator on an operator route, 502 for a login pod that
// failed, 500 for a failure to reach Kubernetes, and 400 with the message as
// the MCP tools show it for the rest.
func (s *webServer) respond(w http.ResponseWriter, status int, v any, err error) {
	var kube apierrors.APIStatus
	switch {
	case err == nil:
		writeJSON(w, status, v)
	case taskStatus(err) != 0:
		writeJSONError(w, taskStatus(err), err.Error())
	case errors.Is(err, ErrNotOperator):
		writeJSONError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, workspace.ErrNotFound), errors.Is(err, workspace.ErrKeyNotFound), errors.Is(err, workspace.ErrNoToken),
		errors.Is(err, control.ErrLoginsOff), errors.Is(err, control.ErrUnknownLogin), errors.Is(err, control.ErrUnknownTemplate),
		errors.Is(err, control.ErrNoModelServer):
		writeJSONError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrLoginPod), errors.Is(err, login.ErrStatus), errors.Is(err, ErrLogout), errors.Is(err, ErrSignInPeer), errors.Is(err, login.ErrPairing):
		s.log.Warn("a login pod or sign-in server failed", "err", err)
		writeJSONError(w, http.StatusBadGateway, err.Error())
	case errors.Is(err, ErrNotRunning), errors.Is(err, ErrNoSignInServer), errors.Is(err, ErrSignInStarting), errors.Is(err, ErrNoRemoteControl), errors.As(err, new(refusal)):
		writeJSONError(w, http.StatusConflict, err.Error())
	case errors.As(err, &kube) && !apierrors.IsAlreadyExists(err), errors.Is(err, context.DeadlineExceeded):
		s.log.Error("a web request failed", "err", err)
		writeJSONError(w, http.StatusInternalServerError, "the hatch API couldn't reach Kubernetes; try again later")
	default:
		writeJSONError(w, http.StatusBadRequest, err.Error())
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// static serves the app's files, and index.html for any path that names no
// file, so the app's own router handles it. SvelteKit's hashed files under
// _app/immutable never change; everything else is revalidated.
func (s *webServer) static() http.Handler {
	root := os.DirFS(s.web.Dir)
	files := http.FileServerFS(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if strings.HasPrefix(name, "_app/immutable/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		if info, err := fs.Stat(root, name); name != "" && err == nil && !info.IsDir() {
			files.ServeHTTP(w, r)
			return
		}
		http.ServeFileFS(w, r, root, "index.html")
	})
}

func withSecurityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "same-origin")
		header.Set("Content-Security-Policy", "frame-ancestors 'none'; base-uri 'none'")
		h.ServeHTTP(w, r)
	})
}
