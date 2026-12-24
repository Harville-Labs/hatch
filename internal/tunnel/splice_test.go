package tunnel

import (
	"net"
	"testing"
	"testing/synctest"
	"time"
)

type halfPipe struct{ net.Conn }

func (halfPipe) CloseWrite() error { return nil }

func TestATunnelEndsSoonAfterItsClientLeavesASilentServer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		target, server := net.Pipe()
		conn, client := net.Pipe()
		defer server.Close()
		_ = client.Close()
		start := time.Now()
		splice(halfPipe{target}, halfPipe{conn}, conn)
		if took := time.Since(start); took > lingers {
			t.Errorf("the tunnel stayed open for %s, want at most %s", took, lingers)
		}
	})
}
