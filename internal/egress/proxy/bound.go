package proxy

import (
	"net"
	"net/netip"
	"sync"
)

type bounded struct {
	net.Listener
	total, each int

	mu   sync.Mutex
	open map[netip.Addr]int
	all  int
}

func bound(l net.Listener, total, each int) net.Listener {
	return &bounded{Listener: l, total: total, each: each, open: map[netip.Addr]int{}}
}

func (b *bounded) Accept() (net.Conn, error) {
	for {
		conn, err := b.Listener.Accept()
		if err != nil {
			return nil, err
		}
		var source netip.Addr
		if addr, err := netip.ParseAddrPort(conn.RemoteAddr().String()); err == nil {
			source = addr.Addr().Unmap()
		}
		if b.take(source) {
			return &counted{Conn: conn, release: sync.OnceFunc(func() { b.give(source) })}, nil
		}
		_ = conn.Close()
	}
}

func (b *bounded) take(source netip.Addr) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.all >= b.total || b.open[source] >= b.each {
		return false
	}
	b.all++
	b.open[source]++
	return true
}

func (b *bounded) give(source netip.Addr) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.all--
	if b.open[source]--; b.open[source] == 0 {
		delete(b.open, source)
	}
}

type counted struct {
	net.Conn
	release func()
}

func (c *counted) Close() error {
	c.release()
	return c.Conn.Close()
}

func (c *counted) CloseWrite() error {
	if half, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return half.CloseWrite()
	}
	return c.Close()
}
