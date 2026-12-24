package proxy

import (
	"net"
	"net/netip"
	"sync"
	"time"
)

type caps struct {
	total, each int

	mu   sync.Mutex
	all  int
	held map[string]int
}

func newCaps(total, each int) *caps {
	return &caps{total: total, each: each, held: map[string]int{}}
}

func (c *caps) take(key string) (release func(), ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.all >= c.total || c.held[key] >= c.each {
		return nil, false
	}
	c.all++
	c.held[key]++
	return sync.OnceFunc(func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.all--
		if c.held[key]--; c.held[key] == 0 {
			delete(c.held, key)
		}
	}), true
}

type admit func(source netip.Addr) (release func(), ok bool)

type bounded struct {
	net.Listener
	sources *caps
	admit   admit
}

func (b *bounded) Accept() (net.Conn, error) {
	for {
		conn, err := b.Listener.Accept()
		if err != nil {
			return nil, err
		}
		source := addressOf(conn.RemoteAddr().String())
		if release, ok := b.sources.take(source.String()); ok {
			return &counted{Conn: conn, source: source, admit: b.admit, releases: []func(){release}}, nil
		}
		_ = conn.Close()
	}
}

func addressOf(remote string) netip.Addr {
	addr, err := netip.ParseAddrPort(remote)
	if err != nil {
		return netip.Addr{}
	}
	return addr.Addr().Unmap()
}

type counted struct {
	net.Conn
	source netip.Addr
	admit  admit
	first  sync.Once

	mu       sync.Mutex
	closed   bool
	releases []func()
}

func (c *counted) Read(p []byte) (int, error) {
	c.first.Do(func() {
		if release, ok := c.admit(c.source); ok {
			c.hold(release)
		} else {
			_ = c.Close()
		}
	})
	return c.Conn.Read(p)
}

func (c *counted) hold(release func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		release()
		return
	}
	c.releases = append(c.releases, release)
}

func (c *counted) Close() error {
	c.mu.Lock()
	releases := c.releases
	c.closed, c.releases = true, nil
	c.mu.Unlock()
	for _, release := range releases {
		release()
	}
	return c.Conn.Close()
}

func (c *counted) CloseWrite() error {
	if half, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return half.CloseWrite()
	}
	return c.Close()
}

type logLimit struct {
	mu    sync.Mutex
	since time.Time
	lines map[netip.Addr]int
}

func (l *logLimit) allow(source netip.Addr) (ok, last bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now := time.Now(); l.lines == nil || now.Sub(l.since) >= logWindow {
		l.since, l.lines = now, map[netip.Addr]int{}
	}
	l.lines[source]++
	return l.lines[source] <= MaxLogLines, l.lines[source] == MaxLogLines
}
