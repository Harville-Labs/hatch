package proxy

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Harville-Labs/hatch/internal/egress"
)

const maxClientHello = 32 << 10

var (
	errServerName = errors.New("the TLS server name isn't the host the tunnel is for, or the tunnel carries no TLS")
	errHostHeader = errors.New("the request's Host isn't the host the tunnel is for")
	errTrace      = errors.New("TRACE would answer with the secret the proxy adds")
	errBusy       = errors.New("too many TLS handshakes at once; try again")
	errHelloRead  = errors.New("read the ClientHello")
)

func (s *Server) connect(w http.ResponseWriter, r *http.Request, q request) {
	secrets, err := egress.SecretsFor(s.Secrets(), q.workspace, q.target)
	if err != nil {
		s.refuse(w, q, err)
		return
	}
	var upstream net.Conn
	if len(secrets) == 0 {
		if upstream, err = s.dial(r.Context(), q.target); err != nil {
			s.refuse(w, q, err)
			return
		}
		defer upstream.Close()
	}
	release, ok := s.handshakes.take(q.workspace.Owner)
	if !ok {
		s.refuse(w, q, errBusy)
		return
	}
	defer release()
	s.tunnels.Add(1)
	defer s.tunnels.Done()
	conn, buffered, err := http.NewResponseController(w).Hijack()
	if err != nil {
		s.record(q, err)
		return
	}
	defer conn.Close()
	early, err := buffered.Reader.Peek(buffered.Reader.Buffered())
	if err != nil {
		s.record(q, err)
		return
	}
	client := &replayed{Conn: conn, r: io.MultiReader(bytes.NewReader(early), conn)}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	context.AfterFunc(ctx, func() {
		_ = conn.Close()
		if upstream != nil {
			_ = upstream.Close()
		}
	})
	go s.recheck(ctx, cancel, q)

	_ = conn.SetDeadline(time.Now().Add(headerTimeout))
	if _, err := io.WriteString(conn, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	hello, err := clientHello(client)
	if err == nil && !sameHost(hello.serverName, q.target.Host) {
		err = errServerName
	}
	if err != nil {
		s.record(q, err)
		return
	}
	client.r = io.MultiReader(bytes.NewReader(hello.raw), client.r)
	if len(secrets) > 0 {
		s.intercept(ctx, client, q, release)
		return
	}
	release()
	_ = conn.SetDeadline(time.Time{})
	s.record(q, nil)
	splice(client, upstream)
}

func sameHost(name, host string) bool {
	return strings.EqualFold(strings.TrimSuffix(name, "."), host)
}

func (s *Server) recheck(ctx context.Context, cancel context.CancelFunc, q request) {
	ticker := time.NewTicker(s.Recheck)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.authorized(ctx, q); isRule(err) {
				s.Log.Info("ended a connection", "workspace", q.workspace.Name, "target", q.target.String(), "err", err)
				cancel()
				return
			}
		}
	}
}

type hello struct {
	serverName string
	raw        []byte
}

func clientHello(conn net.Conn) (hello, error) {
	var h hello
	var raw bytes.Buffer
	seen := false
	peek := &readOnly{Conn: conn, r: io.TeeReader(io.LimitReader(conn, maxClientHello), &raw)}
	err := tls.Server(peek, &tls.Config{GetConfigForClient: func(info *tls.ClientHelloInfo) (*tls.Config, error) {
		h.serverName, seen = info.ServerName, true
		return nil, errHelloRead
	}}).Handshake()
	if !seen {
		if errors.As(err, new(tls.RecordHeaderError)) {
			return hello{}, errServerName
		}
		return hello{}, errors.Join(errHelloRead, err)
	}
	h.raw = raw.Bytes()
	return h, nil
}

type readOnly struct {
	net.Conn
	r io.Reader
}

func (c *readOnly) Read(p []byte) (int, error)  { return c.r.Read(p) }
func (c *readOnly) Write(p []byte) (int, error) { return len(p), nil }

type replayed struct {
	net.Conn
	r io.Reader
}

func (c *replayed) Read(p []byte) (int, error) { return c.r.Read(p) }

func splice(client *replayed, upstream net.Conn) {
	var both sync.WaitGroup
	copyTo := func(dst, src net.Conn) {
		_, err := io.Copy(dst, src)
		if half, ok := dst.(interface{ CloseWrite() error }); ok && err == nil {
			_ = half.CloseWrite()
			return
		}
		_ = client.Close()
		_ = upstream.Close()
	}
	both.Go(func() { copyTo(upstream, client) })
	copyTo(client.Conn, upstream)
	both.Wait()
}

type interceptedKey struct{}

type intercepted struct {
	*tls.Conn
	request request
	once    sync.Once
	closed  chan struct{}
}

func (c *intercepted) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

func (s *Server) intercept(ctx context.Context, client net.Conn, q request, shook func()) {
	conn := &intercepted{Conn: tls.Server(client, s.CA.serverConfig(q.target.Host)), request: q, closed: make(chan struct{})}
	if err := conn.HandshakeContext(ctx); err != nil {
		s.record(q, err)
		return
	}
	shook()
	_ = client.SetDeadline(time.Time{})
	select {
	case s.opened <- conn:
	case <-ctx.Done():
		return
	}
	select {
	case <-conn.closed:
	case <-ctx.Done():
	}
}

func (s *Server) inner(w http.ResponseWriter, r *http.Request) {
	q := r.Context().Value(interceptedKey{}).(request)
	host, err := egress.ParseTarget(r.Host, q.target.Port)
	if err != nil || host != q.target {
		s.refuse(w, q, errHostHeader)
		return
	}
	if err := s.authorized(r.Context(), q); err != nil {
		s.refuse(w, q, err)
		return
	}
	secrets, err := egress.SecretsFor(s.Secrets(), q.workspace, q.target)
	if err != nil {
		s.refuse(w, q, err)
		return
	}
	if r.Method == http.MethodTrace && len(secrets) > 0 {
		s.refuse(w, q, errTrace)
		return
	}
	s.forward(w, r, q, "https", secrets)
}

type openedListener struct {
	conns  chan net.Conn
	once   sync.Once
	closed chan struct{}
	addr   net.Addr
}

func (l *openedListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *openedListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *openedListener) Addr() net.Addr { return l.addr }
