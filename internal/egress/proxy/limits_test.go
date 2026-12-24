package proxy_test

import (
	"bytes"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/egress/proxy"
)

func TestOneWorkspaceCantTakeEveryConnection(t *testing.T) {
	f := newFixture(t)
	open := func() net.Conn {
		conn, err := net.Dial("tcp", f.proxy.Host)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}
	closed := func(conn net.Conn) bool {
		_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		_, err := conn.Read(make([]byte, 1))
		return !os.IsTimeout(err)
	}
	var last net.Conn
	for range proxy.MaxPerConnections {
		last = open()
	}
	if closed(last) {
		t.Fatalf("connection %d was closed", proxy.MaxPerConnections)
	}
	if !closed(open()) {
		t.Fatalf("connection %d from one address stayed open", proxy.MaxPerConnections+1)
	}
	_ = last.Close()
	for try := 0; closed(open()); try++ {
		if try == 10 {
			t.Fatal("a closed connection's place was never given back")
		}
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
