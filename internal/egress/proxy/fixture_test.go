package proxy_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/Harville-Labs/hatch/internal/egress"
	"github.com/Harville-Labs/hatch/internal/egress/proxy"
)

const secretValue = "Bearer hunter2"

type authority struct {
	cert, key []byte
	leaf      tls.Certificate
	pool      *x509.CertPool
}

func leaf(t *testing.T, issuer []byte, issuerKey *ecdsa.PrivateKey) tls.Certificate {
	t.Helper()
	parent, err := x509.ParseCertificate(issuer)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(2), DNSNames: []string{"*.example.com"}, NotBefore: parent.NotBefore, NotAfter: parent.NotAfter}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, key.Public(), issuerKey)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func newAuthority(t *testing.T) authority {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: t.Name()}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	a := authority{leaf: leaf(t, der, key), cert: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), key: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}), pool: x509.NewCertPool()}
	a.pool.AppendCertsFromPEM(a.cert)
	return a
}

func ownAddress(t *testing.T) netip.Addr {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() && p.Addr().IsGlobalUnicast() {
			return p.Addr()
		}
	}
	t.Skip("this machine has no address but loopback")
	return netip.Addr{}
}

func resolver(t *testing.T, hosts map[string]netip.Addr) *net.Resolver {
	t.Helper()
	server, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	go func() {
		query := make([]byte, 512)
		for {
			n, from, err := server.ReadFrom(query)
			if err != nil {
				return
			}
			var labels []string
			at := 12
			for query[at] != 0 {
				labels = append(labels, string(query[at+1:at+1+int(query[at])]))
				at += 1 + int(query[at])
			}
			question := query[12 : at+5]
			addr, known := hosts[strings.Join(labels, ".")]
			answers, code := uint16(0), byte(0x83)
			if known {
				code = 0x80
				if binary.BigEndian.Uint16(question[len(question)-4:]) == 1 {
					answers = 1
				}
			}
			reply := append([]byte{query[0], query[1], 0x85, code, 0, 1, 0, byte(answers), 0, 0, 0, 0}, question...)
			if answers == 1 {
				ip := addr.As4()
				reply = append(append(reply, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4), ip[:]...)
			}
			_, _ = server.WriteTo(reply[:min(len(reply), n+16)], from)
		}
	}()
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp", server.LocalAddr().String())
	}}
}

type fixture struct {
	proxy     *url.URL
	hatchCA   authority
	hostCA    authority
	log       *lockedLog
	workspace atomic.Pointer[egress.Workspace]
	seen      chan *http.Request
	tls, http uint16
	lookup    atomic.Pointer[proxy.Identify]
	lookups   atomic.Int32
}

func newFixture(t *testing.T, trusted ...authority) *fixture {
	t.Helper()
	return newFixtureWith(t, func(*proxy.Server) {}, trusted...)
}

func newFixtureWith(t *testing.T, change func(*proxy.Server), trusted ...authority) *fixture {
	t.Helper()
	own := ownAddress(t)
	f := &fixture{hatchCA: newAuthority(t), hostCA: newAuthority(t), log: &lockedLog{}, seen: make(chan *http.Request, 10)}
	if len(trusted) == 0 {
		trusted = []authority{f.hostCA}
	}
	f.workspace.Store(&egress.Workspace{Name: "dev", Owner: "ada", Limited: true, Allow: []string{"*.example.com"}})

	host := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.seen <- r
		if to := r.URL.Query().Get("to"); to != "" {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		if r.URL.Path == "/slow" {
			stream(w, r)
			return
		}
		_, _ = io.WriteString(w, "hello from "+strings.Split(r.Host, ":")[0])
	}))
	host.TLS = &tls.Config{Certificates: []tls.Certificate{f.hostCA.leaf}}
	plain := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.seen <- r
		if r.URL.Path == "/slow" {
			stream(w, r)
		}
	}))
	f.tls, f.http = listen(t, host, own), listen(t, plain, own)
	host.StartTLS()
	plain.Start()
	t.Cleanup(host.Close)
	t.Cleanup(plain.Close)

	rules, err := egress.ParseRules([]byte(fmt.Sprintf(`{ports: [80, 443], internalHosts: ["api.example.com:%[1]d", "www.example.com:%[1]d", "api.example.com:%[2]d"]}`, f.tls, f.http)))
	if err != nil {
		t.Fatal(err)
	}
	ca, err := proxy.ParseCA(f.hatchCA.cert, f.hatchCA.key)
	if err != nil {
		t.Fatal(err)
	}
	server := &proxy.Server{
		Rules: rules,
		Identify: func(ctx context.Context, addr netip.Addr) (egress.Workspace, error) {
			f.lookups.Add(1)
			if lookup := f.lookup.Load(); lookup != nil {
				return (*lookup)(ctx, addr)
			}
			if w := f.workspace.Load(); w != nil && addr.IsLoopback() {
				return *w, nil
			}
			return egress.Workspace{}, proxy.ErrUnknown
		},
		Secrets: func() []egress.Secret {
			return []egress.Secret{
				{Host: "api.example.com", Port: f.tls, Header: "X-Api-Key", Value: secretValue, Users: []string{"ada"}},
			}
		},
		CA:       ca,
		Upstream: &tls.Config{RootCAs: trusted[0].pool},
		Resolver: resolver(t, map[string]netip.Addr{
			"api.example.com": own, "www.example.com": own,
			"rebound.example.com": netip.MustParseAddr("127.0.0.1"), "metadata.example.com": netip.MustParseAddr("169.254.169.254"), "private.example.com": own,
		}),
		Log:     slog.New(slog.NewTextHandler(f.log, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Metrics: proxy.NewMetrics(prometheus.NewRegistry()),
	}
	change(server)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx, l) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Serve: %v", err)
		}
		if strings.Contains(f.log.String(), secretValue) {
			t.Error("the proxy logged the secret")
		}
	})
	f.proxy = &url.URL{Scheme: "http", Host: l.Addr().String()}
	return f
}

func stream(w http.ResponseWriter, r *http.Request) {
	for r.Context().Err() == nil {
		_, _ = io.WriteString(w, "more")
		_ = http.NewResponseController(w).Flush()
		time.Sleep(20 * time.Millisecond)
	}
}

func listen(t *testing.T, server *httptest.Server, addr netip.Addr) uint16 {
	t.Helper()
	_ = server.Listener.Close()
	l, err := net.Listen("tcp", netip.AddrPortFrom(addr, 0).String())
	if err != nil {
		t.Fatal(err)
	}
	server.Listener = l
	return netip.MustParseAddrPort(l.Addr().String()).Port()
}

func (f *fixture) url(host, path string) string {
	return fmt.Sprintf("https://%s:%d%s", host, f.tls, path)
}

type lockedLog struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

func (f *fixture) client(t *testing.T, roots authority) *http.Client {
	t.Helper()
	transport := &http.Transport{Proxy: http.ProxyURL(f.proxy), TLSClientConfig: &tls.Config{RootCAs: roots.pool}}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, Timeout: 10 * time.Second}
}

func body(t *testing.T, res *http.Response) string {
	t.Helper()
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (f *fixture) dial(t *testing.T, from string) net.Conn {
	t.Helper()
	conn, err := (&net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(from)}}).Dial("tcp", f.proxy.Host)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func (f *fixture) connect(t *testing.T, target string) (int, string, net.Conn) {
	t.Helper()
	conn := f.dial(t, "127.0.0.1")
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err := io.WriteString(conn, "CONNECT "+target+" HTTP/1.1\r\nHost: "+target+"\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	res, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodConnect})
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode == http.StatusOK {
		return res.StatusCode, "", conn
	}
	data, err := io.ReadAll(res.Body)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	return res.StatusCode, string(data), conn
}
