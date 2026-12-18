package login

import (
	"context"
	"net"
	"time"
)

// AwaitIsolation waits until dial fails, which says the workspace
// NetworkPolicy holds this pod, or until ctx ends, and reports whether it
// does. Policy engines such as kube-network-policies learn of a pod only
// after it starts, and until then let its connections through.
func AwaitIsolation(ctx context.Context, dial func(context.Context) error, every time.Duration) bool {
	for {
		if dial(ctx) != nil {
			return ctx.Err() == nil
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(every):
		}
	}
}

// DialTCP connects to addr and hangs up, failing after timeout.
func DialTCP(addr string, timeout time.Duration) func(context.Context) error {
	return func(ctx context.Context) error {
		d := net.Dialer{Timeout: timeout}
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			return err
		}
		return conn.Close()
	}
}
