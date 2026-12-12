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
	"time"

	"github.com/Harville-Labs/hatch/internal/login"
)

const maxLoginAnswer = 16 << 10

var ErrLoginPod = errors.New("the login pod sent no usable answer")

// LoginAgent reads a login pod's status and gives it a code.
type LoginAgent interface {
	Status(ctx context.Context, addr netip.AddrPort, token string) (login.Status, error)
	Code(ctx context.Context, addr netip.AddrPort, token, code string) (login.Status, error)
}

// HTTPLoginAgent talks to hatch-login in a login pod. The pod is treated as
// hostile: each answer is bounded in time and size and must parse as a
// login.Status, and redirects and proxies are refused. Errors never carry
// the code.
func HTTPLoginAgent(statusTimeout, codeTimeout time.Duration) LoginAgent {
	client := func(timeout time.Duration) *http.Client {
		return &http.Client{
			Timeout:       timeout,
			Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	return httpLoginAgent{status: client(statusTimeout), code: client(codeTimeout)}
}

type httpLoginAgent struct{ status, code *http.Client }

func (h httpLoginAgent) Status(ctx context.Context, addr netip.AddrPort, token string) (login.Status, error) {
	return h.do(ctx, h.status, http.MethodGet, "http://"+addr.String()+"/", token, nil)
}

func (h httpLoginAgent) Code(ctx context.Context, addr netip.AddrPort, token, code string) (login.Status, error) {
	body, err := json.Marshal(login.CodeInput{Code: code})
	if err != nil {
		return login.Status{}, err
	}
	return h.do(ctx, h.code, http.MethodPost, "http://"+addr.String()+"/code", token, body)
}

func (h httpLoginAgent) do(ctx context.Context, client *http.Client, method, url, token string, body []byte) (login.Status, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return login.Status{}, fmt.Errorf("%w: %s", ErrLoginPod, method)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		var timeout interface{ Timeout() bool }
		if errors.As(err, &timeout) && timeout.Timeout() {
			return login.Status{}, fmt.Errorf("%w: it didn't answer in time", ErrLoginPod)
		}
		return login.Status{}, fmt.Errorf("%w: it couldn't be reached", ErrLoginPod)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return login.Status{}, fmt.Errorf("%w: status %d", ErrLoginPod, resp.StatusCode)
	}
	var st login.Status
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxLoginAnswer)).Decode(&st); err != nil {
		return login.Status{}, fmt.Errorf("%w: it isn't JSON", ErrLoginPod)
	}
	return login.ParseStatus(st)
}
