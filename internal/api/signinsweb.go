package api

import (
	"fmt"
	"net/http"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func (s *webServer) signInRoutes(mux *http.ServeMux) {
	named := func(r *http.Request) control.NameInput { return control.NameInput{Name: r.PathValue("name")} }
	mux.Handle("GET /api/workspaces/{name}/sign-ins", s.authedCI(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		list, err := s.service.SignIns(r.Context(), user, named(r))
		s.respond(w, http.StatusOK, list, err)
	}))
	mux.Handle("POST /api/workspaces/{name}/reconnect", s.authed(s.reconnect))
	mux.Handle("POST /api/workspaces/{name}/sign-ins/{harness}", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		v, err := s.service.StartSignIn(r.Context(), user, named(r), r.PathValue("harness"))
		s.respond(w, http.StatusOK, v, err)
	}))
	mux.Handle("POST /api/workspaces/{name}/sign-ins/{harness}/code", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		var in LoginCodeInput
		r.Body = http.MaxBytesReader(w, r.Body, login.MaxCode)
		if err := decode(r, &in); err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf(`the body must be {"code": "<the code the sign-in page showed>"}, at most %d KiB`, login.MaxCode>>10))
			return
		}
		v, err := s.service.SendSignInCode(r.Context(), user, named(r), r.PathValue("harness"), in)
		s.respond(w, http.StatusOK, v, err)
	}))
	mux.Handle("POST /api/workspaces/{name}/sign-ins/{harness}/install", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		v, err := s.service.RetryInstall(r.Context(), user, named(r), r.PathValue("harness"))
		s.respond(w, http.StatusOK, v, err)
	}))
	mux.Handle("POST /api/workspaces/{name}/sign-ins/{harness}/pair", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		v, err := s.service.PairDevice(r.Context(), user, named(r), r.PathValue("harness"))
		w.Header().Set("Cache-Control", "no-store")
		s.respond(w, http.StatusOK, v, err)
	}))
	mux.Handle("DELETE /api/workspaces/{name}/sign-ins/{harness}", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		v, err := s.service.SignOut(r.Context(), user, named(r), r.PathValue("harness"))
		s.respond(w, http.StatusOK, v, err)
	}))
}
