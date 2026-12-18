package api

import (
	"fmt"
	"net/http"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const maxModelServerBody = 64 << 10

func (s *webServer) modelServerRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/model-servers", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		list, err := s.service.ModelServers(r.Context(), user)
		s.respond(w, http.StatusOK, list, err)
	}))
	mux.Handle("POST /api/model-servers", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		var in control.ModelServerInput
		r.Body = http.MaxBytesReader(w, r.Body, maxModelServerBody)
		if err := decode(r, &in); err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf(`the body must be {"name": "<name>", "baseURL": "<http(s) URL ending in /v1>", "apiKey": "<optional key>"}: %v`, err))
			return
		}
		list, err := s.service.AddModelServer(r.Context(), user, in)
		s.respond(w, http.StatusCreated, list, err)
	}))
	mux.Handle("PUT /api/model-servers/{name}/models", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		var in control.ModelsInput
		r.Body = http.MaxBytesReader(w, r.Body, maxModelServerBody)
		if err := decode(r, &in); err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf(`the body must be {"models": ["<model ID>", ...]}: %v`, err))
			return
		}
		list, err := s.service.SetModelServerModels(r.Context(), user, r.PathValue("name"), in)
		s.respond(w, http.StatusOK, list, err)
	}))
	mux.Handle("POST /api/model-servers/{name}/check", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		list, err := s.service.CheckModelServer(r.Context(), user, r.PathValue("name"))
		s.respond(w, http.StatusOK, list, err)
	}))
	mux.Handle("DELETE /api/model-servers/{name}", s.authed(func(w http.ResponseWriter, r *http.Request, user workspace.Name) {
		list, err := s.service.RemoveModelServer(r.Context(), user, r.PathValue("name"))
		s.respond(w, http.StatusOK, list, err)
	}))
}
