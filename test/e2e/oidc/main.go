// Command oidc is the end-to-end test's OpenID Connect issuer. It serves the
// discovery document and JWKS the hatch API checks tokens against, and mints
// tokens on GET /mint?sub=<subject>&aud=<audience>&ttl=<duration>; a negative
// ttl mints an expired token. It also runs the authorization code flow for
// the client OIDC_CLIENT_ID with secret OIDC_CLIENT_SECRET, when both are set:
// /authorize takes any subject. It is a test fixture: anyone who reaches it
// can mint tokens.
//
// Usage: oidc <issuer-url> <listen-address> [<authorize-base-url>]
//
// authorize-base-url is where a browser reaches the issuer, when that isn't
// issuer-url; the discovery document names its /authorize there.
package main

import (
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/Harville-Labs/hatch/internal/oidctest"
)

func main() {
	if len(os.Args) != 3 && len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: oidc <issuer-url> <listen-address> [<authorize-base-url>]")
		os.Exit(2)
	}
	issuer, err := oidctest.New(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(os.Args) == 4 {
		issuer.AuthorizeURL = os.Args[3]
	}
	if id, secret := os.Getenv("OIDC_CLIENT_ID"), os.Getenv("OIDC_CLIENT_SECRET"); id != "" && secret != "" {
		issuer.Clients[id] = secret
	}
	mux := http.NewServeMux()
	mux.Handle("/", issuer.Handler())
	mux.HandleFunc("GET /mint", func(w http.ResponseWriter, r *http.Request) {
		ttl, err := time.ParseDuration(r.URL.Query().Get("ttl"))
		if err != nil {
			http.Error(w, "ttl must be a Go duration such as 1h or -1h", http.StatusBadRequest)
			return
		}
		token, err := issuer.Mint(r.URL.Query().Get("sub"), r.URL.Query().Get("aud"), time.Now().Add(ttl))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, token)
	})
	server := &http.Server{Addr: os.Args[2], Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	fmt.Fprintln(os.Stderr, server.ListenAndServe())
	os.Exit(1)
}
