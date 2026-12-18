// Command oidc is the end-to-end test's OpenID Connect issuer. It serves the
// discovery document and JWKS the hatch API checks tokens against, and mints
// tokens on GET /mint?sub=<subject>&aud=<audience>&ttl=<duration>; a negative
// ttl mints an expired token. It also runs the authorization code flow for
// the client OIDC_CLIENT_ID with secret OIDC_CLIENT_SECRET, when both are set:
// /authorize takes any subject. It is a test fixture: anyone who reaches it
// can mint tokens. /mint also takes claims, a JSON object of extra claims
// such as a CI job's repository, and format=actions, which answers as GitHub
// Actions' token endpoint does, {"value": "<token>"}, reading the audience
// from audience as GitHub's client sends it.
//
// Usage: oidc <issuer-url> <listen-address> [<authorize-base-url>]
//
// authorize-base-url is where a browser reaches the issuer, when that isn't
// issuer-url; the discovery document names its /authorize there.
package main

import (
	"encoding/json"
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
		q := r.URL.Query()
		ttl, err := time.ParseDuration(q.Get("ttl"))
		if err != nil {
			http.Error(w, "ttl must be a Go duration such as 1h or -1h", http.StatusBadRequest)
			return
		}
		var claims map[string]any
		if raw := q.Get("claims"); raw != "" {
			if err := json.Unmarshal([]byte(raw), &claims); err != nil {
				http.Error(w, "claims must be a JSON object", http.StatusBadRequest)
				return
			}
		}
		audience := q.Get("aud")
		if audience == "" {
			audience = q.Get("audience")
		}
		token, err := issuer.MintClaims(q.Get("sub"), audience, time.Now().Add(ttl), claims)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if q.Get("format") == "actions" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"value": token})
			return
		}
		fmt.Fprint(w, token)
	})
	server := &http.Server{Addr: os.Args[2], Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	fmt.Fprintln(os.Stderr, server.ListenAndServe())
	os.Exit(1)
}
