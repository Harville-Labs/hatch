// Command oidc is the end-to-end test's OpenID Connect issuer. It serves the
// discovery document and JWKS the hatch API checks tokens against, and mints
// tokens on GET /mint?sub=<subject>&aud=<audience>&ttl=<duration>; a negative
// ttl mints an expired token. It is a test fixture: anyone who reaches it can
// mint tokens.
//
// Usage: oidc <issuer-url> <listen-address>
package main

import (
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/Harville-Labs/hatch/internal/oidctest"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: oidc <issuer-url> <listen-address>")
		os.Exit(2)
	}
	issuer, err := oidctest.New(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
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
