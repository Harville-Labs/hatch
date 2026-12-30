package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"
	"unicode"

	"github.com/Harville-Labs/hatch/internal/login"
)

const (
	maxLoginAnswer  = 16 << 10
	maxRefusalShown = 256
)

var (
	ErrLoginPod   = errors.New("the login pod sent no usable answer")
	ErrSignInPeer = errors.New("the workspace's sign-in server sent no usable answer")
	errNoAnswer   = errors.New("it didn't answer")
)

// LoginAgent reads a login pod's status and gives it a code.
type LoginAgent interface {
	Status(ctx context.Context, addr netip.AddrPort, token string) (login.Status, error)
	Code(ctx context.Context, addr netip.AddrPort, token, code string) (login.Status, error)
}

// SignInAgent drives the sign-in server of a workspace with Remote Control.
type SignInAgent interface {
	Status(ctx context.Context, addr netip.AddrPort, token string) (login.WorkspaceStatus, error)
	Start(ctx context.Context, addr netip.AddrPort, token, harness string) (login.HarnessStatus, error)
	Code(ctx context.Context, addr netip.AddrPort, token, harness, code string) (login.HarnessStatus, error)
	Logout(ctx context.Context, addr netip.AddrPort, token, harness string) (login.HarnessStatus, error)
	RetryInstall(ctx context.Context, addr netip.AddrPort, token, harness string) (login.HarnessStatus, error)
	Pair(ctx context.Context, addr netip.AddrPort, token, harness string) (login.Pairing, error)
	// Reconnect fails with errNoRoute in a workspace whose image is too old.
	Reconnect(ctx context.Context, addr netip.AddrPort, token, harness string, force bool) (login.Reconnected, error)
}

type peer struct {
	quick, slow *http.Client
	unusable    error
}

func newPeer(quick, slow time.Duration, unusable error) peer {
	client := func(timeout time.Duration) *http.Client {
		return &http.Client{
			Timeout:       timeout,
			Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	return peer{quick: client(quick), slow: client(slow), unusable: unusable}
}

type refusal string

func (r refusal) Error() string { return string(r) }

type call struct {
	method, url, token string
	body               any
}

func fetch[T any](ctx context.Context, p peer, client *http.Client, c call, parse func(T) (T, error)) (T, error) {
	var zero T
	var payload []byte
	if c.body != nil {
		var err error
		if payload, err = json.Marshal(c.body); err != nil {
			return zero, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, c.method, c.url, bytes.NewReader(payload))
	if err != nil {
		return zero, fmt.Errorf("%w: %s", p.unusable, c.method)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		var timeout interface{ Timeout() bool }
		if errors.As(err, &timeout) && timeout.Timeout() {
			return zero, fmt.Errorf("%w: %w in time", p.unusable, errNoAnswer)
		}
		return zero, fmt.Errorf("%w: %w; it couldn't be reached", p.unusable, errNoAnswer)
	}
	defer resp.Body.Close()
	limited := io.LimitReader(resp.Body, maxLoginAnswer)
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusConflict:
		text, _ := io.ReadAll(io.LimitReader(limited, maxRefusalShown))
		if line := oneLine(string(text)); line != "" {
			return zero, refusal(line)
		}
		return zero, fmt.Errorf("%w: status %d", p.unusable, resp.StatusCode)
	case http.StatusNotFound:
		return zero, fmt.Errorf("%w: status %d: %w", p.unusable, resp.StatusCode, errNoRoute)
	default:
		return zero, fmt.Errorf("%w: status %d", p.unusable, resp.StatusCode)
	}
	var v T
	if err := json.NewDecoder(limited).Decode(&v); err != nil {
		return zero, fmt.Errorf("%w: it isn't JSON", p.unusable)
	}
	return parse(v)
}

func oneLine(s string) string {
	s = strings.TrimSpace(s)
	if strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) }) >= 0 {
		return ""
	}
	return s
}

// HTTPLoginAgent talks to hatch-login in a login pod.
func HTTPLoginAgent(statusTimeout, codeTimeout time.Duration) LoginAgent {
	return httpLoginAgent{newPeer(statusTimeout, codeTimeout, ErrLoginPod)}
}

type httpLoginAgent struct{ peer }

func (h httpLoginAgent) Status(ctx context.Context, addr netip.AddrPort, token string) (login.Status, error) {
	return fetch(ctx, h.peer, h.quick, call{method: http.MethodGet, url: "http://" + addr.String() + "/", token: token}, login.ParseStatus)
}

func (h httpLoginAgent) Code(ctx context.Context, addr netip.AddrPort, token, code string) (login.Status, error) {
	return fetch(ctx, h.peer, h.slow, call{method: http.MethodPost, url: "http://" + addr.String() + "/code", token: token, body: login.CodeInput{Code: code}}, login.ParseStatus)
}

// HTTPSignInAgent talks to a workspace's sign-in server: quick bounds a
// status, a start or an install retry, slow a code, a sign-out or a
// reconnect.
func HTTPSignInAgent(quick, slow time.Duration) SignInAgent {
	return httpSignInAgent{newPeer(quick, slow, ErrSignInPeer)}
}

type httpSignInAgent struct{ peer }

func (h httpSignInAgent) Status(ctx context.Context, addr netip.AddrPort, token string) (login.WorkspaceStatus, error) {
	return fetch(ctx, h.peer, h.quick, call{method: http.MethodGet, url: "http://" + addr.String() + "/", token: token}, login.ParseWorkspaceStatus)
}

func (h httpSignInAgent) Start(ctx context.Context, addr netip.AddrPort, token, harness string) (login.HarnessStatus, error) {
	return fetch(ctx, h.peer, h.quick, call{method: http.MethodPost, url: h.url(addr, harness, "login"), token: token}, login.ParseHarnessStatus)
}

func (h httpSignInAgent) Code(ctx context.Context, addr netip.AddrPort, token, harness, code string) (login.HarnessStatus, error) {
	return fetch(ctx, h.peer, h.slow, call{method: http.MethodPost, url: h.url(addr, harness, "code"), token: token, body: login.CodeInput{Code: code}}, login.ParseHarnessStatus)
}

func (h httpSignInAgent) Logout(ctx context.Context, addr netip.AddrPort, token, harness string) (login.HarnessStatus, error) {
	return fetch(ctx, h.peer, h.slow, call{method: http.MethodPost, url: h.url(addr, harness, "logout"), token: token}, login.ParseHarnessStatus)
}

func (h httpSignInAgent) RetryInstall(ctx context.Context, addr netip.AddrPort, token, harness string) (login.HarnessStatus, error) {
	return fetch(ctx, h.peer, h.quick, call{method: http.MethodPost, url: h.url(addr, harness, "install"), token: token}, login.ParseHarnessStatus)
}

func (h httpSignInAgent) Pair(ctx context.Context, addr netip.AddrPort, token, harness string) (login.Pairing, error) {
	return fetch(ctx, h.peer, h.quick, call{method: http.MethodPost, url: h.url(addr, harness, "pair"), token: token}, login.ParsePairing)
}

func (h httpSignInAgent) Reconnect(ctx context.Context, addr netip.AddrPort, token, harness string, force bool) (login.Reconnected, error) {
	return fetch(ctx, h.peer, h.slow, call{method: http.MethodPost, url: h.url(addr, harness, "reconnect"), token: token, body: login.ReconnectInput{Force: force}}, login.ParseReconnected)
}

func (httpSignInAgent) url(addr netip.AddrPort, harness, action string) string {
	return "http://" + addr.String() + "/" + harness + "/" + action
}
