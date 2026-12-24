package proxy_test

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/egress"
	"github.com/Harville-Labs/hatch/internal/egress/proxy"
)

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
	deadline := time.Now().Add(10 * time.Second)
	for {
		res, err = client.Get(f.url("api.example.com", "/"))
		if err != nil {
			t.Fatal(err)
		}
		text := body(t, res)
		if res.StatusCode == http.StatusForbidden && strings.Contains(text, egress.ErrNotAllowed.Error()) {
			return
		}
		if res.StatusCode != http.StatusOK {
			t.Fatalf("after the list shrank: %d %s, want 200 or 403", res.StatusCode, text)
		}
		<-f.seen
		if time.Now().After(deadline) {
			t.Fatalf("after the list shrank: %d %s, want 403", res.StatusCode, text)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
