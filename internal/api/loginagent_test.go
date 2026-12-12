package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/login"
)

func loginPod(t *testing.T, h http.HandlerFunc) netip.AddrPort {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return netip.MustParseAddrPort(srv.Listener.Addr().String())
}

func TestHTTPLoginAgentSendsTheTokenAndTheCode(t *testing.T) {
	addr := loginPod(t, func(w http.ResponseWriter, r *http.Request) {
		var in login.CodeInput
		_ = json.NewDecoder(r.Body).Decode(&in)
		if r.Header.Get("Authorization") != "Bearer tok" || r.URL.Path != "/code" || in.Code != "abc#def" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"state":"loggedIn"}`))
	})
	got, err := api.HTTPLoginAgent(time.Second, time.Second).Code(context.Background(), addr, "tok", "abc#def")
	if err != nil || got.State != login.LoggedIn {
		t.Fatalf("Code = %+v, %v", got, err)
	}
}

func TestHTTPLoginAgentRefusesHostileAnswers(t *testing.T) {
	const code = "the-code#state"
	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"a redirect", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://169.254.169.254/", http.StatusFound)
		}},
		{"an error status", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, code, http.StatusInternalServerError) }},
		{"a state outside the table", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"state":"admin"}`)) }},
		{"a URL that isn't https", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"state":"pending","url":"javascript:alert(1)"}`))
		}},
		{"a body that isn't JSON", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(code)) }},
		{"an oversized body", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"message":"` + strings.Repeat("x", 1<<20) + `","state":"loggedIn"}`))
		}},
		{"an answer slower than the timeout", func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			addr := loginPod(t, tt.handler)
			got, err := api.HTTPLoginAgent(200*time.Millisecond, 200*time.Millisecond).Code(context.Background(), addr, "tok", code)
			if err == nil {
				t.Fatalf("Code accepted %+v", got)
			}
			if strings.Contains(err.Error(), code) {
				t.Fatalf("the error holds the code: %v", err)
			}
			if !errors.Is(err, api.ErrLoginPod) && !errors.Is(err, login.ErrStatus) {
				t.Fatalf("error %v isn't a login pod error", err)
			}
		})
	}
}
