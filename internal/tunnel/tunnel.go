// Package tunnel carries TCP connections to a workspace's own ports, those
// bound to loopback included, over one HTTP upgrade each. It does no
// authentication: wrap the Handler in your own.
package tunnel

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	protocol = "hatch-tunnel"
	dialWait = 5 * time.Second
	lingers  = 30 * time.Second
	maxReply = 8 << 10
)

var (
	// ErrRefused means nothing listens on the port.
	ErrRefused = errors.New("nothing listens on that port in the workspace")
	// ErrNoServer means the workspace serves no tunnels.
	ErrNoServer = errors.New("the workspace serves no tunnels")
)

// Handler serves GET /tunnel/{port}: it connects to localhost:port and turns
// the request's connection into that one.
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /tunnel/{port}", func(w http.ResponseWriter, r *http.Request) {
		port, err := strconv.ParseUint(r.PathValue("port"), 10, 16)
		if err != nil || port == 0 || r.Header.Get("Upgrade") != protocol {
			http.Error(w, "a tunnel needs a port and Upgrade: "+protocol, http.StatusBadRequest)
			return
		}
		target, err := (&net.Dialer{Timeout: dialWait}).DialContext(r.Context(), "tcp", net.JoinHostPort("localhost", strconv.FormatUint(port, 10)))
		if err != nil {
			http.Error(w, ErrRefused.Error(), http.StatusBadGateway)
			return
		}
		defer target.Close()
		conn, buffered, err := http.NewResponseController(w).Hijack()
		if err != nil {
			http.Error(w, "this connection can't become a tunnel", http.StatusInternalServerError)
			return
		}
		defer conn.Close()
		if _, err := fmt.Fprintf(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: %s\r\n\r\n", protocol); err != nil {
			return
		}
		splice(target, conn, buffered.Reader)
	})
	return mux
}

func splice(target, conn net.Conn, fromClient io.Reader) {
	done := make(chan struct{}, 2)
	pipe := func(dst net.Conn, src io.Reader) {
		_, _ = io.Copy(dst, src)
		if half, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = half.CloseWrite()
		}
		_ = dst.SetReadDeadline(time.Now().Add(lingers))
		done <- struct{}{}
	}
	go pipe(target, fromClient)
	go pipe(conn, target)
	<-done
	<-done
}

// Dialer connects to a workspace's pod.
type Dialer func(ctx context.Context, network, addr string) (net.Conn, error)

// Dial opens a connection to port in the workspace whose Handler, behind
// token, serves at addr. A nil dial connects directly.
func Dial(ctx context.Context, dial Dialer, addr, token string, port int) (net.Conn, error) {
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	ctx, cancel := context.WithTimeout(ctx, 2*dialWait)
	defer cancel()
	conn, err := dial(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	opened, err := open(conn, addr, token, port)
	if !stop() && err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return nil, errors.Join(err, conn.Close())
	}
	return opened, nil
}

func open(conn net.Conn, addr, token string, port int) (net.Conn, error) {
	if _, err := fmt.Fprintf(conn, "GET /tunnel/%d HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\nConnection: Upgrade\r\nUpgrade: %s\r\n\r\n", port, addr, token, protocol); err != nil {
		return nil, err
	}
	reply := &io.LimitedReader{R: conn, N: maxReply}
	reader := bufio.NewReader(reply)
	resp, err := http.ReadResponse(reader, nil)
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode == http.StatusSwitchingProtocols && strings.EqualFold(resp.Header.Get("Upgrade"), protocol):
		reply.N = math.MaxInt64
		return &tunnelConn{Conn: conn, reader: reader}, nil
	case resp.StatusCode == http.StatusBadGateway:
		return nil, ErrRefused
	}
	return nil, fmt.Errorf("%w: it answered %s", ErrNoServer, resp.Status)
}

type tunnelConn struct {
	net.Conn

	reader *bufio.Reader
}

func (c *tunnelConn) Read(p []byte) (int, error) { return c.reader.Read(p) }
