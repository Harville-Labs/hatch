package proxy

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"syscall"

	"github.com/Harville-Labs/hatch/internal/egress"
)

type forwardKey struct{}

type forwarding struct {
	request
	scheme  string
	secrets []egress.Secret
}

func (s *Server) forward(w http.ResponseWriter, r *http.Request, q request, scheme string, secrets []egress.Secret) {
	s.forwarder.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), forwardKey{}, forwarding{q, scheme, secrets})))
}

func (s *Server) newForwarder() *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
				t, err := egress.ParseTarget(addr, 0)
				if err != nil {
					return nil, err
				}
				return s.dial(ctx, t)
			},
			TLSClientConfig:        s.Upstream,
			TLSHandshakeTimeout:    dialTimeout,
			DisableKeepAlives:      true,
			DisableCompression:     true,
			MaxResponseHeaderBytes: maxHeaderBytes,
		},
		FlushInterval: -1,
		ErrorLog:      slog.NewLogLogger(s.Log.Handler(), slog.LevelDebug),
		Rewrite: func(p *httputil.ProxyRequest) {
			f := p.In.Context().Value(forwardKey{}).(forwarding)
			p.Out.URL = &url.URL{Scheme: f.scheme, Host: f.target.String(), Path: p.In.URL.Path, RawPath: p.In.URL.RawPath, RawQuery: p.In.URL.RawQuery}
			p.Out.Trailer = nil
			if f.scheme == "http" {
				p.Out.Header.Del("Connection")
				p.Out.Header.Del("Upgrade")
			}
			for name := range p.Out.Header {
				for _, secret := range f.secrets {
					if egress.SameHeader(name, secret.Header) {
						delete(p.Out.Header, name)
					}
				}
			}
			for _, secret := range f.secrets {
				p.Out.Header.Set(secret.Header, secret.Value)
			}
		},
		ModifyResponse: func(r *http.Response) error {
			s.record(r.Request.Context().Value(forwardKey{}).(forwarding).request, nil)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			s.refuse(w, r.Context().Value(forwardKey{}).(forwarding).request, err)
		},
	}
}

func (s *Server) dial(ctx context.Context, t egress.Target) (net.Conn, error) {
	d := net.Dialer{Timeout: dialTimeout, Resolver: s.Resolver, ControlContext: func(_ context.Context, _, address string, _ syscall.RawConn) error {
		addr, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		return s.Rules.Dialable(t, addr.Addr())
	}}
	return d.DialContext(ctx, "tcp", t.String())
}
