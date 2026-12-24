package tunnel_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/tunnel"
)

const token = "workspace-token"

func listen(t *testing.T) (net.Listener, int) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l, l.Addr().(*net.TCPAddr).Port
}

func TestATunnelCarriesBothDirectionsToALoopbackPort(t *testing.T) {
	srv := httptest.NewServer(login.Bearer(token, tunnel.Handler()))
	defer srv.Close()
	l, port := listen(t)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("hi "))
		_, _ = io.Copy(conn, conn)
	}()
	conn, err := tunnel.Dial(context.Background(), nil, srv.Listener.Addr().String(), token, port)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("there")); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len("hi there"))
	if _, err := io.ReadFull(conn, got); err != nil || string(got) != "hi there" {
		t.Fatalf("read %q, %v; want what the server sent and echoed", got, err)
	}
}

func TestATunnelNeedsTheTokenAndAListener(t *testing.T) {
	srv := httptest.NewServer(login.Bearer(token, tunnel.Handler()))
	defer srv.Close()
	l, port := listen(t)
	if _, err := tunnel.Dial(context.Background(), nil, srv.Listener.Addr().String(), "wrong", port); !errors.Is(err, tunnel.ErrNoServer) {
		t.Errorf("a wrong token: %v, want ErrNoServer", err)
	}
	_ = l.Close()
	if _, err := tunnel.Dial(context.Background(), nil, srv.Listener.Addr().String(), token, port); !errors.Is(err, tunnel.ErrRefused) {
		t.Errorf("a closed port: %v, want ErrRefused", err)
	}
	old := httptest.NewServer(http.NotFoundHandler())
	defer old.Close()
	if _, err := tunnel.Dial(context.Background(), nil, old.Listener.Addr().String(), token, port); !errors.Is(err, tunnel.ErrNoServer) {
		t.Errorf("a workspace without tunnels: %v, want ErrNoServer", err)
	}
}

func TestDialReadsNoMoreThanAShortReply(t *testing.T) {
	l, _ := listen(t)
	sent := make(chan int, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		n, _ := io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nX-Endless: ")
		chunk := bytes.Repeat([]byte("a"), 1<<20)
		for err == nil && n < 256<<20 {
			var m int
			m, err = conn.Write(chunk)
			n += m
		}
		sent <- n
	}()
	if conn, err := tunnel.Dial(context.Background(), nil, l.Addr().String(), token, 3000); err == nil {
		_ = conn.Close()
		t.Error("an endless reply opened a tunnel")
	}
	if n := <-sent; n >= 256<<20 {
		t.Errorf("Dial took all %d bytes of an endless reply", n)
	}
}
