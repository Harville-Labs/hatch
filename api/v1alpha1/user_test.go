package v1alpha1_test

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"os"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"sigs.k8s.io/yaml"
)

func sshKeyPattern(t *testing.T) *regexp.Regexp {
	t.Helper()
	data, err := os.ReadFile("../../charts/hatch/crds/hatch.harville.dev_users.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var crd struct {
		Spec struct {
			Versions []struct {
				Schema struct {
					OpenAPIV3Schema struct {
						Properties struct {
							Spec struct {
								Properties struct {
									SSHKeys struct {
										Items struct {
											Pattern string `json:"pattern"`
										} `json:"items"`
									} `json:"sshKeys"`
								} `json:"properties"`
							} `json:"spec"`
						} `json:"properties"`
					} `json:"openAPIV3Schema"`
				} `json:"schema"`
			} `json:"versions"`
		} `json:"spec"`
	}
	if err := yaml.Unmarshal(data, &crd); err != nil {
		t.Fatal(err)
	}
	return regexp.MustCompile(crd.Spec.Versions[0].Schema.OpenAPIV3Schema.Properties.Spec.Properties.SSHKeys.Items.Pattern)
}

func authorizedLine(t *testing.T, raw any) string {
	t.Helper()
	key, err := ssh.NewPublicKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}

func TestUserSSHKeyPattern(t *testing.T) {
	pattern := sshKeyPattern(t)
	edPub, _, _ := ed25519.GenerateKey(rand.Reader)
	ecKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	rsaKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	ed := authorizedLine(t, edPub)

	accepted := []string{
		ed,
		ed + " ada@laptop",
		authorizedLine(t, &ecKey.PublicKey),
		authorizedLine(t, &rsaKey.PublicKey) + " work key",
	}
	for _, line := range accepted {
		if !pattern.MatchString(line) {
			t.Errorf("CRD rejects the authorized_keys line %q", line)
		}
	}
	rejected := []string{
		"",
		`from="10.0.0.0/8" ` + ed,
		`command="/bin/sh" ` + ed,
		"ssh-dss AAAAB3NzaC1kc3M=",
		ed + "\n" + ed,
		"ssh-ed25519",
	}
	for _, line := range rejected {
		if pattern.MatchString(line) {
			t.Errorf("CRD accepts %q, want it rejected", line)
		}
	}
}

func TestUserOIDCNeedsAnIssuerURLAndASubject(t *testing.T) {
	data, err := os.ReadFile("../../charts/hatch/crds/hatch.harville.dev_users.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var crd struct {
		Spec struct {
			Versions []struct {
				Schema struct {
					OpenAPIV3Schema struct {
						Properties struct {
							Spec struct {
								Required   []string `json:"required"`
								Properties struct {
									OIDC struct {
										Required   []string `json:"required"`
										Properties struct {
											Issuer  struct{ Pattern string } `json:"issuer"`
											Subject struct {
												MinLength int `json:"minLength"`
											} `json:"subject"`
										} `json:"properties"`
									} `json:"oidc"`
								} `json:"properties"`
							} `json:"spec"`
						} `json:"properties"`
					} `json:"openAPIV3Schema"`
				} `json:"schema"`
			} `json:"versions"`
		} `json:"spec"`
	}
	if err := yaml.Unmarshal(data, &crd); err != nil {
		t.Fatal(err)
	}
	spec := crd.Spec.Versions[0].Schema.OpenAPIV3Schema.Properties.Spec
	oidc := spec.Properties.OIDC
	if strings.Contains(strings.Join(spec.Required, " "), "oidc") {
		t.Error("spec.oidc is required; a User may reach hatch over SSH only")
	}
	if got := strings.Join(oidc.Required, " "); got != "issuer subject" {
		t.Errorf("spec.oidc requires %q; want issuer and subject", got)
	}
	if oidc.Properties.Subject.MinLength != 1 {
		t.Errorf("spec.oidc.subject minLength is %d; want 1", oidc.Properties.Subject.MinLength)
	}
	issuer := regexp.MustCompile(oidc.Properties.Issuer.Pattern)
	for _, ok := range []string{"https://auth.example.com/application/o/hatch/", "http://oidc.oidc.svc:8080"} {
		if !issuer.MatchString(ok) {
			t.Errorf("the CRD rejects the issuer %q", ok)
		}
	}
	for _, bad := range []string{"", "auth.example.com", "https://", "https://auth.example.com/ x"} {
		if issuer.MatchString(bad) {
			t.Errorf("the CRD accepts the issuer %q", bad)
		}
	}
}
