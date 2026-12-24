package proxy_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/egress"
	"github.com/Harville-Labs/hatch/internal/egress/proxy"
)

func closed(conn net.Conn) bool {
	_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	_, err := conn.Read(make([]byte, 1))
	return !os.IsTimeout(err)
}

func TestOneWorkspaceCantTakeEveryConnection(t *testing.T) {
	f := newFixture(t)
	var last net.Conn
	for range proxy.MaxPerConnections {
		last = f.dial(t, "127.0.0.1")
	}
	if closed(last) {
		t.Fatalf("connection %d was closed", proxy.MaxPerConnections)
	}
	if !closed(f.dial(t, "127.0.0.1")) {
		t.Fatalf("connection %d from one address stayed open", proxy.MaxPerConnections+1)
	}
	_ = last.Close()
	for try := 0; closed(f.dial(t, "127.0.0.1")); try++ {
		if try == 10 {
			t.Fatal("a closed connection's place was never given back")
		}
	}
}

func TestOneOwnersWorkspacesCantTakeEveryConnection(t *testing.T) {
	f := newFixture(t)
	whole := proxy.MaxOwnerConnections / proxy.MaxPerConnections
	var last net.Conn
	for i := range proxy.MaxOwnerConnections {
		last = f.dial(t, fmt.Sprintf("127.0.0.%d", 1+i/proxy.MaxPerConnections))
	}
	if closed(last) {
		t.Fatalf("connection %d was closed", proxy.MaxOwnerConnections)
	}
	next := fmt.Sprintf("127.0.0.%d", 1+whole)
	if !closed(f.dial(t, next)) {
		t.Fatalf("connection %d of one owner stayed open", proxy.MaxOwnerConnections+1)
	}
	_ = last.Close()
	for try := 0; closed(f.dial(t, next)); try++ {
		if try == 10 {
			t.Fatal("a closed connection's place was never given back")
		}
	}
}

func TestHandshakesAreBounded(t *testing.T) {
	f := newFixture(t)
	target := fmt.Sprintf("api.example.com:%d", f.tls)
	var last net.Conn
	for i := range proxy.MaxOwnerHandshakes {
		status, text, conn := f.connect(t, target)
		if status != http.StatusOK {
			t.Fatalf("handshake %d: %d %s", i+1, status, text)
		}
		last = conn
	}
	if status, text, _ := f.connect(t, target); status != http.StatusServiceUnavailable {
		t.Fatalf("handshake %d of one owner: %d %q, want 503", proxy.MaxOwnerHandshakes+1, status, text)
	}
	_ = last.Close()
	for try := 0; ; try++ {
		if status, _, _ := f.connect(t, target); status == http.StatusOK {
			return
		}
		if try == 50 {
			t.Fatal("a finished handshake's place was never given back")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestALongClientHelloIsCutOff(t *testing.T) {
	f := newFixture(t)
	_, _, conn := f.connect(t, fmt.Sprintf("api.example.com:%d", f.tls))
	const record = 16 << 10
	fragment := append([]byte{22, 3, 1, record >> 8, 0}, make([]byte, record)...)
	copy(fragment[5:], []byte{1, 0, 0xff, 0xff})
	for range 2 {
		if _, err := conn.Write(fragment); err != nil {
			t.Fatal(err)
		}
	}
	if !closed(conn) {
		t.Error("the proxy still reads a ClientHello past 32 KiB")
	}
}

func TestLookupsOfOneWorkspaceAreMerged(t *testing.T) {
	f := newFixture(t)
	slow := proxy.Identify(func(context.Context, netip.Addr) (egress.Workspace, error) {
		time.Sleep(300 * time.Millisecond)
		return *f.workspace.Load(), nil
	})
	f.lookup.Store(&slow)
	var asked sync.WaitGroup
	for range 40 {
		asked.Go(func() { _, _, _ = f.connect(t, "evil.net:443") })
	}
	asked.Wait()
	if got := f.lookups.Load(); got != 1 {
		t.Errorf("40 connections at once made %d lookups, want 1", got)
	}
}

func TestALookupThatHangsIsRefused(t *testing.T) {
	f := newFixture(t)
	hung := proxy.Identify(func(ctx context.Context, _ netip.Addr) (egress.Workspace, error) {
		select {
		case <-ctx.Done():
			return egress.Workspace{}, ctx.Err()
		case <-t.Context().Done():
			return egress.Workspace{}, t.Context().Err()
		}
	})
	f.lookup.Store(&hung)
	if status, text, _ := f.connect(t, "www.example.com:443"); status != http.StatusServiceUnavailable {
		t.Errorf("a workspace no lookup names: %d %q, want 503", status, text)
	}
}

func TestRefusalsDontFloodTheLog(t *testing.T) {
	f := newFixture(t)
	long := strings.Repeat("a", 30<<10)
	for range proxy.MaxLogLines + 20 {
		if status, _, _ := f.connect(t, long+":443"); status != http.StatusForbidden {
			t.Fatalf("a %d-byte host: %d, want 403", len(long), status)
		}
	}
	text := f.log.String()
	if got := strings.Count(text, "msg=refused"); got != proxy.MaxLogLines {
		t.Errorf("%d refusals logged %d lines, want %d", proxy.MaxLogLines+20, got, proxy.MaxLogLines)
	}
	if strings.Contains(text, strings.Repeat("a", 200)) {
		t.Error("the log holds the whole of a long host")
	}
}

func TestRequestsNeverShareAConnectionToTheHost(t *testing.T) {
	f := newFixture(t)
	for _, url := range []string{f.url("api.example.com", "/"), fmt.Sprintf("http://api.example.com:%d/", f.http)} {
		client, from := f.client(t, f.hatchCA), map[string]bool{}
		for range 3 {
			res, err := client.Get(url)
			if err != nil {
				t.Fatal(err)
			}
			_ = body(t, res)
			from[(<-f.seen).RemoteAddr] = true
		}
		if len(from) != 3 {
			t.Errorf("3 requests to %s came over %d connections, want 3", url, len(from))
		}
	}
}

func TestAShorterListEndsAPlainRequestInProgress(t *testing.T) {
	f := newFixtureWith(t, func(s *proxy.Server) { s.Recheck = 50 * time.Millisecond })
	res, err := f.client(t, f.hatchCA).Get(fmt.Sprintf("http://api.example.com:%d/slow", f.http))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if _, err := io.ReadFull(res.Body, make([]byte, 8)); err != nil {
		t.Fatal(err)
	}
	f.workspace.Store(&egress.Workspace{Name: "dev", Owner: "ada", Limited: true})
	ended := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, res.Body)
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("the request outlived its domain's place on the list")
	}
}

func TestABadEntryOfTheSecretIsNamedAndSkipped(t *testing.T) {
	dir := t.TempDir()
	var log bytes.Buffer
	secrets := &proxy.SecretDir{Dir: dir, Log: slog.New(slog.NewTextHandler(&log, nil))}
	for name, entry := range map[string]string{
		"good": "{host: api.example.com, header: X-Api-Key, value: hunter2, users: [ada]}",
		"bad":  "{host: api.example.com, header: X-Api-Key, value: hunter2}",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(entry), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := secrets.Secrets(); len(got) != 1 || got[0].Value != "hunter2" {
		t.Fatalf("Secrets = %d entries, want the good one", len(got))
	}
	if text := log.String(); !strings.Contains(text, "bad: users") || strings.Contains(text, "hunter2") {
		t.Errorf("log = %q, want the bad entry's name and problem without its value", text)
	}
}
