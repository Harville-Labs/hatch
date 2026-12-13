package screen_test

import (
	"bufio"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Harville-Labs/hatch/internal/screen"
)

func TestVNCPassesTheWebSocketToWebsockify(t *testing.T) {
	var path string
	websockify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		_ = rw.Flush()
		_, _ = io.Copy(conn, rw)
	}))
	defer websockify.Close()
	sidecar := httptest.NewServer(screen.Handler(":99", strings.TrimPrefix(websockify.URL, "http://"), slog.New(slog.DiscardHandler)))
	defer sidecar.Close()

	req, _ := http.NewRequest(http.MethodGet, sidecar.URL+screen.VNCPath, nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSwitchingProtocols || path != "/websockify" {
		t.Fatalf("status %d at %q; want 101 from websockify's /websockify", resp.StatusCode, path)
	}
	conn := resp.Body.(io.ReadWriter)
	_, _ = conn.Write([]byte("RFB 003.008\n"))
	if line, err := bufio.NewReader(conn).ReadString('\n'); err != nil || line != "RFB 003.008\n" {
		t.Fatalf("echo = %q, %v", line, err)
	}
}
