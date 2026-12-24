// Package proxy is hatch's outbound HTTP proxy. Workspaces under egress
// control reach the internet only through it.
package proxy

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"golang.org/x/sync/errgroup"

	"github.com/Harville-Labs/hatch/internal/egress"
)

const (
	headerTimeout  = 10 * time.Second
	requestTimeout = time.Hour
	idleTimeout    = 2 * time.Minute
	dialTimeout    = 10 * time.Second
	drainTimeout   = 20 * time.Second
	recheckEvery   = 30 * time.Second
	logWindow      = time.Minute
	maxHeaderBytes = 64 << 10

	MaxConnections      = 1024
	MaxPerConnections   = 128
	MaxOwnerConnections = 256
	MaxHandshakes       = 256
	MaxOwnerHandshakes  = 64
	MaxLogLines         = 60
)

// ErrUnknown is why Identify can't name the workspace at an address.
var ErrUnknown = errors.New("no running workspace has this address")

// Identify names the workspace whose running pod has addr. It must fail
// rather than guess.
type Identify func(ctx context.Context, addr netip.Addr) (egress.Workspace, error)

// Server proxies HTTPS over CONNECT and plain HTTP requests.
type Server struct {
	Rules    egress.Rules
	Identify Identify
	Secrets  func() []egress.Secret
	CA       *CA
	// Upstream verifies the hosts the proxy opens TLS to itself; nil means
	// the system's roots.
	Upstream *tls.Config
	// Resolver looks up the hosts; nil means the system's.
	Resolver *net.Resolver
	Log      *slog.Logger
	Metrics  *Metrics
	// Recheck is how often an open connection is held against its workspace's
	// allow list again; zero means every 30 seconds.
	Recheck time.Duration

	workspaces identities
	owners     *caps
	handshakes *caps
	logged     logLimit
	forwarder  *httputil.ReverseProxy
	opened     chan net.Conn
	tunnels    sync.WaitGroup
}

type Metrics struct {
	requests *prometheus.CounterVec
}

func NewMetrics(r prometheus.Registerer) *Metrics {
	m := &Metrics{requests: prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "hatch_egress_requests_total",
		Help: "Tunnels and requests workspaces asked the egress proxy for, by result: allowed, refused by a rule, or failed.",
	}, []string{"result"})}
	r.MustRegister(m.requests)
	for _, result := range []string{"allowed", "refused", "failed"} {
		m.requests.WithLabelValues(result)
	}
	return m
}

// Serve accepts workspaces on l until ctx ends, then gives open tunnels
// drainTimeout to finish.
func (s *Server) Serve(ctx context.Context, l net.Listener) error {
	s.workspaces.lookup = s.Identify
	s.forwarder = s.newForwarder()
	s.opened = make(chan net.Conn)
	s.owners = newCaps(MaxConnections, MaxOwnerConnections)
	s.handshakes = newCaps(MaxHandshakes, MaxOwnerHandshakes)
	if s.Recheck <= 0 {
		s.Recheck = recheckEvery
	}
	base, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	outer := s.server(base, http.HandlerFunc(s.outer))
	inner := s.server(base, http.HandlerFunc(s.inner))
	inner.ConnContext = func(ctx context.Context, c net.Conn) context.Context {
		return context.WithValue(ctx, interceptedKey{}, c.(*intercepted).request)
	}
	group, ctx := errgroup.WithContext(ctx)
	workspaces := &bounded{Listener: l, sources: newCaps(MaxConnections, MaxPerConnections), admit: func(source netip.Addr) (func(), bool) {
		w, _ := s.workspaces.await(base, source)
		return s.owners.take(w.Owner)
	}}
	group.Go(func() error { return serve(outer, workspaces) })
	group.Go(func() error {
		return serve(inner, &openedListener{conns: s.opened, closed: make(chan struct{}), addr: l.Addr()})
	})
	group.Go(func() error {
		<-ctx.Done()
		drain, done := context.WithTimeout(context.WithoutCancel(ctx), drainTimeout)
		defer done()
		_ = outer.Shutdown(drain)
		_ = inner.Shutdown(drain)
		context.AfterFunc(drain, cancel)
		s.tunnels.Wait()
		return nil
	})
	return group.Wait()
}

func (s *Server) server(base context.Context, h http.Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: headerTimeout,
		ReadTimeout:       requestTimeout,
		WriteTimeout:      requestTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
		ErrorLog:          slog.NewLogLogger(s.Log.Handler(), slog.LevelDebug),
		BaseContext:       func(net.Listener) context.Context { return base },
	}
}

func serve(server *http.Server, l net.Listener) error {
	if err := server.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

type request struct {
	source    netip.Addr
	workspace egress.Workspace
	target    egress.Target
}

func (s *Server) outer(w http.ResponseWriter, r *http.Request) {
	scheme := "http"
	var fallback uint16 = 80
	switch {
	case r.Method == http.MethodConnect:
		scheme, fallback = "https", 443
	case r.URL.Scheme != "http" || r.URL.Host == "":
		http.Error(w, "hatch-egress is a proxy: send CONNECT, or a request for an http:// URL", http.StatusBadRequest)
		return
	}
	q := request{source: addressOf(r.RemoteAddr)}
	var err error
	if q.workspace, err = s.workspaces.get(r.Context(), q.source); err == nil {
		if q.target, err = egress.ParseTarget(r.Host, fallback); err == nil {
			err = s.Rules.Authorize(q.workspace, q.target)
		}
	}
	switch {
	case err != nil:
		s.refuse(w, q, err)
	case scheme == "https":
		s.connect(w, r, q)
	default:
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		go s.recheck(ctx, cancel, q)
		s.forward(w, r.WithContext(ctx), q, scheme, nil)
	}
}

func (s *Server) authorized(ctx context.Context, q request) error {
	w, err := s.workspaces.get(ctx, q.source)
	if err != nil {
		return err
	}
	if w.Name != q.workspace.Name || w.Owner != q.workspace.Owner {
		return ErrUnknown
	}
	return s.Rules.Authorize(w, q.target)
}

func isRule(err error) bool {
	for _, rule := range []error{egress.ErrDomain, egress.ErrNotLimited, egress.ErrNotAllowed, egress.ErrCeiling, egress.ErrPort, egress.ErrAddress, ErrUnknown, errServerName, errHostHeader, errTrace} {
		if errors.Is(err, rule) {
			return true
		}
	}
	return false
}

func (s *Server) record(q request, err error) {
	attrs := []any{"workspace", q.workspace.Name, "owner", q.workspace.Owner, "source", q.source.String(), "target", q.target.String()}
	if err == nil {
		s.Metrics.requests.WithLabelValues("allowed").Inc()
		s.Log.Debug("allowed", attrs...)
		return
	}
	result, level := "failed", slog.LevelWarn
	if isRule(err) {
		result, level = "refused", slog.LevelInfo
	}
	s.Metrics.requests.WithLabelValues(result).Inc()
	ok, last := s.logged.allow(q.source)
	if !ok {
		return
	}
	attrs = append(attrs, "err", err)
	if last {
		attrs = append(attrs, "note", "logging no more of this workspace's failures for up to "+logWindow.String())
	}
	s.Log.Log(context.Background(), level, result, attrs...)
}

func (s *Server) refuse(w http.ResponseWriter, q request, err error) {
	s.record(q, err)
	status, message := http.StatusBadGateway, "couldn't reach the host"
	switch {
	case isRule(err):
		status, message = http.StatusForbidden, err.Error()
	case errors.Is(err, egress.ErrSecretClash):
		message = err.Error()
	case errors.Is(err, errBusy):
		status, message = http.StatusServiceUnavailable, err.Error()
	case q.workspace.Name == "":
		status, message = http.StatusServiceUnavailable, "couldn't check which workspace this is; try again"
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Hatch-Egress", message)
	w.WriteHeader(status)
	_, _ = io.WriteString(w, "hatch-egress: "+q.target.Host+": "+message+"\n")
}
