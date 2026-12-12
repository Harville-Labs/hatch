package idler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/idler"
)

func serve(t *testing.T, h http.HandlerFunc) netip.AddrPort {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return netip.MustParseAddrPort(srv.Listener.Addr().String())
}

func TestHTTPProbeReadsTheReport(t *testing.T) {
	addr := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"idleSeconds":95,"remoteControl":{"claude":"connected"}}`))
	})
	got, err := idler.HTTPProbe(time.Second)(context.Background(), addr)
	if err != nil || got.IdleSeconds != 95 || got.RemoteControl["claude"] != "connected" {
		t.Fatalf("probe = %+v, %v; want 95s and claude connected", got, err)
	}
}

func TestHTTPProbeRefusesHostileAnswers(t *testing.T) {
	var redirected atomic.Bool
	target := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		redirected.Store(true)
		_, _ = w.Write([]byte(`{"idleSeconds":99999}`))
	})
	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"a redirect elsewhere", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://"+target.String()+"/", http.StatusFound)
		}},
		{"an error status", func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "nope", http.StatusInternalServerError)
		}},
		{"a negative idle time", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"idleSeconds":-1}`))
		}},
		{"an idle time that overflows", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"idleSeconds":9223372036854775807}`))
		}},
		{"a body that isn't JSON", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`idle`))
		}},
		{"an oversized body", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"pad":"` + strings.Repeat("x", 1<<20) + `","idleSeconds":99999}`))
		}},
		{"an answer slower than the timeout", func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
			_, _ = w.Write([]byte(`{"idleSeconds":99999}`))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			addr := serve(t, tt.handler)
			got, err := idler.HTTPProbe(200*time.Millisecond)(context.Background(), addr)
			if err == nil {
				t.Fatalf("probe accepted %v", got)
			}
		})
	}
	if redirected.Load() {
		t.Fatal("the probe followed a redirect")
	}
}
