package proxy

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"sync"
	"time"
)

const leafLifetime = 24 * time.Hour

// CA signs the certificates workspaces see for the hosts with a secret.
type CA struct {
	cert *x509.Certificate
	key  any
	leaf *ecdsa.PrivateKey

	mu     sync.Mutex
	leaves map[string]*tls.Certificate
}

func ParseCA(certPEM, keyPEM []byte) (*CA, error) {
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("the egress CA must be a PEM certificate and its key, as scripts/create-egress-ca.sh makes: %w", err)
	}
	if !pair.Leaf.IsCA {
		return nil, errors.New("the egress CA's certificate isn't a CA certificate; make one with scripts/create-egress-ca.sh")
	}
	if time.Now().After(pair.Leaf.NotAfter) {
		return nil, fmt.Errorf("the egress CA expired on %s; replace it as docs/operate/egress.md says", pair.Leaf.NotAfter.Format(time.DateOnly))
	}
	leaf, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	return &CA{cert: pair.Leaf, key: pair.PrivateKey, leaf: leaf, leaves: map[string]*tls.Certificate{}}, nil
}

func (c *CA) serverConfig(host string) *tls.Config {
	return &tls.Config{
		MinVersion:     tls.VersionTLS12,
		NextProtos:     []string{"http/1.1"},
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return c.certificate(host) },
	}
}

func (c *CA) certificate(host string) (*tls.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if cert, ok := c.leaves[host]; ok && now.Before(cert.Leaf.NotAfter.Add(-leafLifetime/2)) {
		return cert, nil
	}
	template := &x509.Certificate{
		DNSNames:    []string{host},
		NotBefore:   now.Add(-time.Hour),
		NotAfter:    now.Add(leafLifetime),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, c.cert, c.leaf.Public(), c.key)
	if err != nil {
		return nil, fmt.Errorf("sign a certificate for %s: %w", host, err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	cert := &tls.Certificate{Certificate: [][]byte{der, c.cert.Raw}, PrivateKey: c.leaf, Leaf: leaf}
	c.leaves[host] = cert
	return cert, nil
}
