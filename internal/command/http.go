package command

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

const maxBody = 4 << 20

// Handler serves r under /commands and /files.
func Handler(r *Runner) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /commands", func(w http.ResponseWriter, req *http.Request) {
		serve(w, req, func(in RunInput) (View, error) { return r.Run(req.Context(), in) })
	})
	mux.HandleFunc("GET /commands/{id}", func(w http.ResponseWriter, req *http.Request) {
		wait, _ := strconv.Atoi(req.URL.Query().Get("wait"))
		v, err := r.Get(req.Context(), req.PathValue("id"), wait)
		respond(w, v, err)
	})
	mux.HandleFunc("POST /commands/{id}/stop", func(w http.ResponseWriter, req *http.Request) {
		v, err := r.Stop(req.Context(), req.PathValue("id"))
		respond(w, v, err)
	})
	mux.HandleFunc("POST /files/read", func(w http.ResponseWriter, req *http.Request) { serve(w, req, r.Read) })
	mux.HandleFunc("POST /files/write", func(w http.ResponseWriter, req *http.Request) { serve(w, req, r.Write) })
	return mux
}

func serve[In, Out any](w http.ResponseWriter, req *http.Request, op func(In) (Out, error)) {
	var in In
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, maxBody)).Decode(&in); err != nil {
		respond(w, nil, fmt.Errorf("%w: %w", ErrInvalid, err))
		return
	}
	out, err := op(in)
	respond(w, out, err)
}

type failure struct {
	Error string `json:"error"`
}

func respond(w http.ResponseWriter, v any, err error) {
	status := http.StatusOK
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrMissing):
		status = http.StatusNotFound
	case errors.Is(err, ErrInvalid):
		status = http.StatusBadRequest
	case err != nil:
		status = http.StatusInternalServerError
	}
	if err != nil {
		v = failure{Error: err.Error()}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// ErrNoServer means the workspace serves something, but no commands.
var ErrNoServer = errors.New("it serves no commands")

// Error is what a workspace answered in place of a result.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Client calls the Handler at Base, such as http://10.0.0.5:8224, with
// Token as its bearer token.
type Client struct {
	HTTP  *http.Client
	Base  string
	Token string
}

func (c *Client) Run(ctx context.Context, in RunInput) (View, error) {
	return call[View](ctx, c, http.MethodPost, "/commands", in)
}

func (c *Client) Get(ctx context.Context, id string, wait int) (View, error) {
	return call[View](ctx, c, http.MethodGet, "/commands/"+url.PathEscape(id)+"?wait="+strconv.Itoa(wait), nil)
}

func (c *Client) Stop(ctx context.Context, id string) (View, error) {
	return call[View](ctx, c, http.MethodPost, "/commands/"+url.PathEscape(id)+"/stop", nil)
}

func (c *Client) Read(ctx context.Context, in ReadInput) (File, error) {
	return call[File](ctx, c, http.MethodPost, "/files/read", in)
}

func (c *Client) Write(ctx context.Context, in WriteInput) (Written, error) {
	return call[Written](ctx, c, http.MethodPost, "/files/write", in)
}

func call[Out any](ctx context.Context, c *Client, method, path string, in any) (Out, error) {
	var out Out
	body, err := json.Marshal(in)
	if err != nil {
		return out, err
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return out, err
	}
	if resp.StatusCode != http.StatusOK {
		var f failure
		if json.Unmarshal(data, &f) != nil || f.Error == "" {
			return out, ErrNoServer
		}
		return out, &Error{Status: resp.StatusCode, Message: f.Error[:min(len(f.Error), 2<<10)]}
	}
	return out, json.Unmarshal(data, &out)
}
