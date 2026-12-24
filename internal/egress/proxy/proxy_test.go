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
	log       *bytes.Buffer
	workspace atomic.Pointer[egress.Workspace]
	seen      chan *http.Request
	tls, http uint16
}

func newFixture(t *testing.T, trusted ...authority) *fixture {
	t.Helper()
	own := ownAddress(t)
	f := &fixture{hatchCA: newAuthority(t), hostCA: newAuthority(t), log: &bytes.Buffer{}, seen: make(chan *http.Request, 10)}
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
		_, _ = io.WriteString(w, "hello from "+strings.Split(r.Host, ":")[0])
	}))
	host.TLS = &tls.Config{Certificates: []tls.Certificate{f.hostCA.leaf}}
	plain := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { f.seen <- r }))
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
		Identify: func(_ context.Context, addr netip.Addr) (egress.Workspace, error) {
			if w := f.workspace.Load(); w != nil && addr == netip.MustParseAddr("127.0.0.1") {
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
		Log:     slog.New(slog.NewTextHandler(&lockedWriter{w: f.log}, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Metrics: proxy.NewMetrics(prometheus.NewRegistry()),
	}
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

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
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

func TestAHostWithoutASecretIsTunneledUntouched(t *testing.T) {
	f := newFixture(t)
	res, err := f.client(t, f.hostCA).Get(f.url("www.example.com", "/"))
	if err != nil {
		t.Fatal(err)
	}
	if got := body(t, res); got != "hello from www.example.com" {
		t.Fatalf("body = %q", got)
	}
	if got := (<-f.seen).Header.Get("X-Api-Key"); got != "" {
		t.Errorf("www.example.com got X-Api-Key %q, want none", got)
	}
}

func TestASecretReplacesEveryCopyTheWorkspaceSends(t *testing.T) {
	f := newFixture(t)
	req, err := http.NewRequest(http.MethodPost, f.url("api.example.com", "/v1/x%2Fy?q=1"), strings.NewReader("payload"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header = http.Header{"X-Api-Key": {"mine"}, "x_api_key": {"mine"}, "Connection": {"X-Api-Key"}, "X-Other": {"kept"}}
	res, err := f.client(t, f.hatchCA).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if got := body(t, res); got != "hello from api.example.com" {
		t.Fatalf("body = %q", got)
	}
	seen := <-f.seen
	if got := seen.Header.Values("X-Api-Key"); len(got) != 1 || got[0] != secretValue {
		t.Errorf("X-Api-Key = %q, want only the secret", got)
	}
	for name, values := range seen.Header {
		if name != "X-Api-Key" && strings.Contains(strings.Join(values, ""), "mine") {
			t.Errorf("the workspace's own copy got through as %s", name)
		}
	}
	if seen.Header.Get("X-Other") != "kept" || seen.RequestURI != "/v1/x%2Fy?q=1" {
		t.Errorf("the rest of the request changed: %s %v", seen.RequestURI, seen.Header)
	}
}

func TestARedirectCarriesNoSecretToAnotherHost(t *testing.T) {
	f := newFixture(t)
	both := authority{pool: f.hatchCA.pool.Clone()}
	both.pool.AppendCertsFromPEM(f.hostCA.cert)
	res, err := f.client(t, both).Get(f.url("api.example.com", "/?to="+f.url("www.example.com", "/")))
	if err != nil {
		t.Fatal(err)
	}
	_ = body(t, res)
	if first := <-f.seen; first.Header.Get("X-Api-Key") != secretValue {
		t.Error("api.example.com didn't get the secret")
	}
	if second := <-f.seen; !strings.HasPrefix(second.Host, "www.") || second.Header.Get("X-Api-Key") != "" {
		t.Errorf("after the redirect %s got X-Api-Key %q, want none", second.Host, second.Header.Get("X-Api-Key"))
	}
}

func TestTheProxyVerifiesTheHostBeforeSendingASecret(t *testing.T) {
	f := newFixture(t, newAuthority(t))
	res, err := f.client(t, f.hatchCA).Get(f.url("api.example.com", "/"))
	if err != nil {
		t.Fatal(err)
	}
	if text := body(t, res); res.StatusCode != http.StatusBadGateway {
		t.Errorf("a host with an untrusted certificate: %d %s, want 502", res.StatusCode, text)
	}
	if len(f.seen) != 0 {
		t.Error("a host with an untrusted certificate got the request")
	}
}

func TestPlainHTTPGetsNoSecret(t *testing.T) {
	f := newFixture(t)
	res, err := f.client(t, f.hatchCA).Get(fmt.Sprintf("http://api.example.com:%d/", f.http))
	if err != nil {
		t.Fatal(err)
	}
	if text := body(t, res); res.StatusCode != http.StatusOK {
		t.Fatalf("plain HTTP: %d %s", res.StatusCode, text)
	}
	if got := (<-f.seen).Header.Get("X-Api-Key"); got != "" {
		t.Errorf("a plain HTTP request got X-Api-Key %q, want none", got)
	}
}

func TestRefusals(t *testing.T) {
	f := newFixture(t)
	for _, tt := range []struct{ name, host, want string }{
		{"an unlisted host", "evil.net:443", egress.ErrNotAllowed.Error()},
		{"another port", "www.example.com:22", egress.ErrPort.Error()},
		{"an address", "1.1.1.1:443", egress.ErrDomain.Error()},
		{"a name that resolves to loopback", "rebound.example.com:443", egress.ErrAddress.Error()},
		{"a name that resolves to the metadata service", "metadata.example.com:443", egress.ErrAddress.Error()},
		{"a name that resolves to a private address", "private.example.com:443", egress.ErrAddress.Error()},
		{"a name that doesn't resolve", "missing.example.com:443", "couldn't reach the host"},
	} {
		if tt.host == "private.example.com:443" && !ownAddress(t).IsPrivate() {
			continue
		}
		status, text, conn := f.connect(t, tt.host)
		_ = conn.Close()
		if status == http.StatusOK || !strings.Contains(text, tt.want) {
			t.Errorf("%s: %d %q, want a refusal saying %q", tt.name, status, text, tt.want)
		}
	}
}

func TestATunnelCarriesOnlyTLSForItsOwnHost(t *testing.T) {
	f := newFixture(t)
	for _, host := range []string{"www.example.com", "api.example.com"} {
		for name, serverName := range map[string]string{"another host": "evil.net", "a sibling": "wrong.example.com", "no server name": "127.0.0.1"} {
			_, _, conn := f.connect(t, fmt.Sprintf("%s:%d", host, f.tls))
			err := tls.Client(conn, &tls.Config{ServerName: serverName, RootCAs: f.hostCA.pool}).Handshake()
			if err == nil || errors.As(err, new(*tls.CertificateVerificationError)) {
				t.Errorf("a tunnel to %s carried TLS for %s: %v", host, name, err)
			}
			_ = conn.Close()
		}
		_, _, conn := f.connect(t, fmt.Sprintf("%s:%d", host, f.tls))
		_, _ = io.WriteString(conn, "GET / HTTP/1.1\r\nHost: "+host+"\r\n\r\n")
		if data, _ := io.ReadAll(conn); len(data) > 0 {
			t.Errorf("a tunnel to %s without TLS answered %q", host, data)
		}
	}
	if len(f.seen) != 0 {
		t.Error("a refused tunnel reached the host")
	}
}

func TestARequestForAnotherHostInsideATunnelIsRefused(t *testing.T) {
	f := newFixture(t)
	for name, change := range map[string]func(*http.Request){
		"another Host": func(r *http.Request) { r.Host = "www.example.com" },
		"TRACE":        func(r *http.Request) { r.Method = http.MethodTrace },
	} {
		req, err := http.NewRequest(http.MethodGet, f.url("api.example.com", "/"), nil)
		if err != nil {
			t.Fatal(err)
		}
		change(req)
		res, err := f.client(t, f.hatchCA).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if text := body(t, res); res.StatusCode != http.StatusForbidden || strings.Contains(text, secretValue) {
			t.Errorf("%s: %d %s, want 403", name, res.StatusCode, text)
		}
	}
	if len(f.seen) != 0 {
		t.Error("a refused request reached the host")
	}
}

func TestAnUnknownSourceIsRefused(t *testing.T) {
	f := newFixture(t)
	f.workspace.Store(nil)
	status, text, conn := f.connect(t, "www.example.com:443")
	_ = conn.Close()
	if status != http.StatusForbidden || !strings.Contains(text, proxy.ErrUnknown.Error()) {
		t.Fatalf("an address no workspace has: %d %q, want 403", status, text)
	}
}

func TestAShorterListHoldsForAnOpenConnection(t *testing.T) {
	f := newFixture(t)
	client := f.client(t, f.hatchCA)
	res, err := client.Get(f.url("api.example.com", "/"))
	if err != nil {
		t.Fatal(err)
	}
	_ = body(t, res)
	f.workspace.Store(&egress.Workspace{Name: "dev", Owner: "ada", Limited: true, Allow: []string{"other.org"}})
	time.Sleep(2100 * time.Millisecond)
	res, err = client.Get(f.url("api.example.com", "/"))
	if err != nil {
		t.Fatal(err)
	}
	if text := body(t, res); res.StatusCode != http.StatusForbidden || !strings.Contains(text, egress.ErrNotAllowed.Error()) {
		t.Errorf("after the list shrank: %d %s, want 403", res.StatusCode, text)
	}
}

func (f *fixture) connect(t *testing.T, target string) (int, string, net.Conn) {
	t.Helper()
	conn, err := net.Dial("tcp", f.proxy.Host)
	if err != nil {
		t.Fatal(err)
	}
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
