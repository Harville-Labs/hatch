package oidctest

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"html/template"
	"net/http"
	"net/url"
	"time"
)

// grant is what a code or refresh token stands for.
type grant struct {
	subject     string
	clientID    string
	redirectURI string
	challenge   string
	nonce       string
}

var form = template.Must(template.New("authorize").Parse(`<!doctype html>
<title>Test issuer sign-in</title>
<form method="get">
{{range $k, $v := .}}<input type="hidden" name="{{$k}}" value="{{index $v 0}}">
{{end}}<label>Subject <input name="subject" autofocus></label>
<button>Sign in</button>
</form>
`))

// authorize asks for a subject, then sends the browser back to the client's
// redirect_uri with a code for that subject and the client's state.
func (i *Issuer) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	subject := q.Get("subject")
	if subject == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = form.Execute(w, q)
		return
	}
	redirect, err := url.Parse(q.Get("redirect_uri"))
	switch {
	case q.Get("response_type") != "code":
		http.Error(w, "response_type must be code", http.StatusBadRequest)
		return
	case i.Clients[q.Get("client_id")] == "":
		http.Error(w, "client_id is not a registered client", http.StatusBadRequest)
		return
	case err != nil || !redirect.IsAbs():
		http.Error(w, "redirect_uri must be an absolute URL", http.StatusBadRequest)
		return
	case q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "":
		http.Error(w, "PKCE with code_challenge_method S256 is required", http.StatusBadRequest)
		return
	}
	code := rand.Text()
	i.mu.Lock()
	i.codes[code] = grant{subject: subject, clientID: q.Get("client_id"), redirectURI: q.Get("redirect_uri"), challenge: q.Get("code_challenge"), nonce: q.Get("nonce")}
	i.mu.Unlock()
	back := redirect.Query()
	back.Set("code", code)
	back.Set("state", q.Get("state"))
	redirect.RawQuery = back.Encode()
	http.Redirect(w, r, redirect.String(), http.StatusFound)
}

// token answers the authorization_code grant, checking the client secret,
// the redirect URI and the PKCE verifier, and the refresh_token grant, which
// rotates the refresh token.
func (i *Issuer) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	clientID, secret, ok := r.BasicAuth()
	if !ok {
		clientID, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	want, known := i.Clients[clientID]
	if !known || subtle.ConstantTimeCompare([]byte(secret), []byte(want)) != 1 {
		oauthError(w, http.StatusUnauthorized, "invalid_client")
		return
	}
	g, ok := i.redeem(r.PostForm)
	if !ok || g.clientID != clientID {
		oauthError(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	expiry := i.now().Add(i.ttl())
	idToken, err := i.mint(g.subject, clientID, g.nonce, expiry, nil)
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error")
		return
	}
	refresh := rand.Text()
	i.mu.Lock()
	i.refresh[refresh] = grant{subject: g.subject, clientID: clientID}
	i.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  idToken,
		"token_type":    "Bearer",
		"expires_in":    int(i.ttl().Seconds()),
		"id_token":      idToken,
		"refresh_token": refresh,
	})
}

// redeem spends a code or refresh token once.
func (i *Issuer) redeem(form url.Values) (grant, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	switch form.Get("grant_type") {
	case "authorization_code":
		g, ok := i.codes[form.Get("code")]
		delete(i.codes, form.Get("code"))
		sum := sha256.Sum256([]byte(form.Get("code_verifier")))
		challenge := base64.RawURLEncoding.EncodeToString(sum[:])
		return g, ok && g.redirectURI == form.Get("redirect_uri") && subtle.ConstantTimeCompare([]byte(challenge), []byte(g.challenge)) == 1
	case "refresh_token":
		g, ok := i.refresh[form.Get("refresh_token")]
		delete(i.refresh, form.Get("refresh_token"))
		return grant{subject: g.subject, clientID: g.clientID}, ok
	}
	return grant{}, false
}

func (i *Issuer) ttl() time.Duration {
	if i.TTL > 0 {
		return i.TTL
	}
	return time.Hour
}

func oauthError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}
