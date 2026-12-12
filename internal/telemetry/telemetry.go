// Package telemetry serves what operators watch hatch with: Prometheus
// metrics, liveness and readiness, and structured logs.
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const (
	probeTimeout      = 2 * time.Second
	readHeaderTimeout = 5 * time.Second
)

// Log is a validated log format and level.
type Log struct {
	json  bool
	level slog.Level
}

// ParseLog takes format "text" or "json" and level "debug", "info", "warn" or
// "error".
func ParseLog(format, level string) (Log, error) {
	var l Log
	if err := l.level.UnmarshalText([]byte(level)); err != nil {
		return Log{}, fmt.Errorf("log level %q must be debug, info, warn or error", level)
	}
	switch format {
	case "text":
	case "json":
		l.json = true
	default:
		return Log{}, fmt.Errorf("log format %q must be text or json", format)
	}
	return l, nil
}

func (l Log) Handler(w io.Writer) slog.Handler {
	options := &slog.HandlerOptions{Level: l.level}
	if l.json {
		return slog.NewJSONHandler(w, options)
	}
	return slog.NewTextHandler(w, options)
}

func (l Log) Logger(w io.Writer) *slog.Logger {
	return slog.New(l.Handler(w))
}

// NewRegistry returns a registry with the Go runtime and process collectors.
func NewRegistry() *prometheus.Registry {
	r := prometheus.NewRegistry()
	r.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	return r
}

// Server serves /metrics from Gatherer, and /healthz and /readyz, which
// answer 200 while Live and Ready return nil.
type Server struct {
	Gatherer prometheus.Gatherer
	Live     func(context.Context) error
	Ready    func(context.Context) error
	Log      *slog.Logger
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(s.Gatherer, promhttp.HandlerOpts{
		ErrorLog: slog.NewLogLogger(s.Log.Handler(), slog.LevelError),
	}))
	mux.Handle("GET /healthz", s.probe("not live", s.Live))
	mux.Handle("GET /readyz", s.probe("not ready", s.Ready))
	return mux
}

func (s *Server) probe(failure string, check func(context.Context) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), probeTimeout)
		defer cancel()
		if err := check(ctx); err != nil {
			s.Log.Warn(failure, "err", err)
			http.Error(w, failure+": "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, "ok\n")
	})
}

// Serve serves Handler on l until ctx ends.
func (s *Server) Serve(ctx context.Context, l net.Listener) error {
	server := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: readHeaderTimeout,
		ErrorLog:          slog.NewLogLogger(s.Log.Handler(), slog.LevelDebug),
	}
	go func() {
		<-ctx.Done()
		_ = server.Close()
	}()
	if err := server.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Always is a check for a process that is live and ready while it serves.
func Always(context.Context) error { return nil }
