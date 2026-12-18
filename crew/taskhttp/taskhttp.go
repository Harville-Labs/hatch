// Package taskhttp carries the task operations over plain HTTP and JSON, so a
// service such as hatch's API can drive a task.Store that runs elsewhere.
// It does no authentication: wrap the Handler in your own.
package taskhttp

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

	"github.com/Harville-Labs/hatch/crew/task"
)

const maxBody = task.MaxPrompt + 16<<10

// Backend is what the Handler serves: task.Store, usually.
type Backend interface {
	Start(ctx context.Context, in task.StartInput) (task.View, error)
	Get(ctx context.Context, in task.GetInput) (task.View, error)
	List(ctx context.Context, in task.ListInput) (task.List, error)
	Send(ctx context.Context, in task.SendInput) (task.View, error)
	Cancel(ctx context.Context, in task.IDInput) (task.View, error)
}

// Handler serves b under /tasks.
func Handler(b Backend) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /tasks", func(w http.ResponseWriter, r *http.Request) {
		var in task.StartInput
		if !decode(w, r, &in) {
			return
		}
		v, err := b.Start(r.Context(), in)
		respond(w, http.StatusCreated, v, err)
	})
	mux.HandleFunc("GET /tasks", func(w http.ResponseWriter, r *http.Request) {
		l, err := b.List(r.Context(), task.ListInput{})
		respond(w, http.StatusOK, l, err)
	})
	mux.HandleFunc("GET /tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		wait, _ := strconv.Atoi(r.URL.Query().Get("wait"))
		v, err := b.Get(r.Context(), task.GetInput{ID: r.PathValue("id"), Wait: wait})
		respond(w, http.StatusOK, v, err)
	})
	mux.HandleFunc("POST /tasks/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		var in task.SendInput
		if !decode(w, r, &in) {
			return
		}
		in.ID = r.PathValue("id")
		v, err := b.Send(r.Context(), in)
		respond(w, http.StatusOK, v, err)
	})
	mux.HandleFunc("POST /tasks/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		v, err := b.Cancel(r.Context(), task.IDInput{ID: r.PathValue("id")})
		respond(w, http.StatusOK, v, err)
	})
	return mux
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("the body must be one JSON object of at most %d KiB: %v", maxBody>>10, err))
		return false
	}
	return true
}

func respond(w http.ResponseWriter, status int, v any, err error) {
	switch {
	case err == nil:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	case errors.Is(err, task.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, task.ErrBusy), errors.Is(err, task.ErrNoSession):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, task.ErrUnavailable):
		writeError(w, http.StatusInternalServerError, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

// Error is a refusal the Handler answered. Is matches the task error its
// status stands for.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

func (e *Error) Is(target error) bool {
	switch e.Status {
	case http.StatusNotFound:
		return target == task.ErrNotFound
	case http.StatusConflict:
		return target == task.ErrBusy
	case http.StatusInternalServerError:
		return target == task.ErrUnavailable
	}
	return false
}

// Client calls a Handler at Base, such as http://10.0.0.5:8224. Header, when
// set, adds headers such as Authorization to every request.
type Client struct {
	HTTP   *http.Client
	Base   string
	Header http.Header
}

const maxAnswer = 4 << 20

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, body)
	if err != nil {
		return err
	}
	for k, v := range c.Header {
		req.Header[k] = v
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &e) != nil || e.Error == "" {
			e.Error = fmt.Sprintf("the task server answered %s", resp.Status)
		}
		return &Error{Status: resp.StatusCode, Message: task.Clean(e.Error, task.MaxError)}
	}
	return json.Unmarshal(data, out)
}

func (c *Client) Start(ctx context.Context, in task.StartInput) (task.View, error) {
	var v task.View
	return v, c.do(ctx, http.MethodPost, "/tasks", in, &v)
}

func (c *Client) Get(ctx context.Context, in task.GetInput) (task.View, error) {
	var v task.View
	return v, c.do(ctx, http.MethodGet, "/tasks/"+url.PathEscape(in.ID)+"?wait="+strconv.Itoa(in.Wait), nil, &v)
}

func (c *Client) List(ctx context.Context, _ task.ListInput) (task.List, error) {
	var l task.List
	return l, c.do(ctx, http.MethodGet, "/tasks", nil, &l)
}

func (c *Client) Send(ctx context.Context, in task.SendInput) (task.View, error) {
	var v task.View
	return v, c.do(ctx, http.MethodPost, "/tasks/"+url.PathEscape(in.ID)+"/messages", task.SendInput{Prompt: in.Prompt}, &v)
}

func (c *Client) Cancel(ctx context.Context, in task.IDInput) (task.View, error) {
	var v task.View
	return v, c.do(ctx, http.MethodPost, "/tasks/"+url.PathEscape(in.ID)+"/cancel", nil, &v)
}
