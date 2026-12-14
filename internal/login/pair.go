package login

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	// openCodeService is the file the running `opencode serve --service`
	// writes with its address and password, and removes when it stops.
	openCodeService = ".local/state/opencode/service.json"
	maxOpenCode     = 64 << 10
	// MaxPairing is the longest a pairing link may live: OpenCode's last 5
	// minutes.
	MaxPairing = 10 * time.Minute
)

var (
	ErrNoPairing    = errors.New("hatch can't pair a device with this harness from the web")
	ErrNotConnected = errors.New("its Remote Control isn't connected yet; pair once it is")
	ErrNoRelay      = errors.New("OpenCode's relay isn't up yet; try again in a minute")
	ErrPairing      = errors.New("the workspace answered with something that isn't a pairing link")
)

// Pairing is a one-time link that pairs a phone or browser with a harness's
// Remote Control server. It is a credential: it is never logged, stored or
// sent anywhere but to the workspace's owner.
type Pairing struct {
	URL       string `json:"url"`
	ExpiresIn int    `json:"expiresIn"`
}

var pairingPath = regexp.MustCompile(`^/auth/connect/[A-Za-z0-9_-]{8,128}$`)

// ParsePairing checks a pairing from a workspace, which the API treats as
// hostile: an https link to OpenCode's /auth/connect/<code> with nothing after
// it, that expires within MaxPairing. Its errors never hold the link.
func ParsePairing(p Pairing) (Pairing, error) {
	if !httpsURL(p.URL) {
		return Pairing{}, fmt.Errorf("%w: the link isn't an https URL", ErrPairing)
	}
	u, _ := url.Parse(p.URL)
	if !pairingPath.MatchString(u.EscapedPath()) || u.RawQuery != "" || u.Fragment != "" || strings.HasSuffix(p.URL, "?") || strings.HasSuffix(p.URL, "#") {
		return Pairing{}, fmt.Errorf("%w: the link isn't a pairing link", ErrPairing)
	}
	if p.ExpiresIn <= 0 || time.Duration(p.ExpiresIn)*time.Second > MaxPairing {
		return Pairing{}, fmt.Errorf("%w: it doesn't expire within %s", ErrPairing, MaxPairing)
	}
	return p, nil
}

// openCodeServer is what the running service says about itself.
type openCodeServer struct {
	URL      string `json:"url"`
	Password string `json:"password"`
}

// pairOpenCode asks the workspace's own OpenCode service for a pairing code,
// as `opencode pair --remote` does, and builds the link on its relay address.
// It reaches the service only on loopback, with the password the service
// wrote for its own CLI, and never starts one.
func pairOpenCode(ctx context.Context, home fs.FS, client *http.Client) (Pairing, error) {
	server, err := readOpenCodeServer(home)
	if err != nil {
		return Pairing{}, err
	}
	var info struct {
		URLs []string `json:"urls"`
	}
	if err := callOpenCode(ctx, client, server, http.MethodGet, "/api/info", &info); err != nil {
		return Pairing{}, err
	}
	relay := ""
	for _, u := range info.URLs {
		if httpsURL(u) {
			relay = strings.TrimRight(u, "/")
			break
		}
	}
	if relay == "" {
		return Pairing{}, ErrNoRelay
	}
	var code struct {
		Code      string `json:"code"`
		ExpiresIn int    `json:"expires_in"`
	}
	if err := callOpenCode(ctx, client, server, http.MethodPost, "/api/pair", &code); err != nil {
		return Pairing{}, err
	}
	return ParsePairing(Pairing{URL: relay + "/auth/connect/" + code.Code, ExpiresIn: code.ExpiresIn})
}

func readOpenCodeServer(home fs.FS) (openCodeServer, error) {
	f, err := home.Open(openCodeService)
	if err != nil {
		return openCodeServer{}, ErrNotConnected
	}
	defer f.Close()
	var s openCodeServer
	if err := json.NewDecoder(io.LimitReader(f, maxOpenCode)).Decode(&s); err != nil || s.Password == "" {
		return openCodeServer{}, errors.New("OpenCode's service file holds no address and password; restart its Remote Control")
	}
	u, err := url.Parse(s.URL)
	if err != nil || u.Scheme != "http" || u.User != nil || (u.Path != "" && u.Path != "/") {
		return openCodeServer{}, errors.New("OpenCode's service isn't at a loopback http address")
	}
	addr, err := netip.ParseAddrPort(u.Host)
	if err != nil || !addr.Addr().IsLoopback() {
		return openCodeServer{}, errors.New("OpenCode's service isn't at a loopback http address")
	}
	s.URL = "http://" + addr.String()
	return s, nil
}

func callOpenCode(ctx context.Context, client *http.Client, s openCodeServer, method, path string, into any) error {
	req, err := http.NewRequestWithContext(ctx, method, s.URL+path, nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth("opencode", s.Password)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("OpenCode's service didn't answer; its Remote Control may be restarting")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("OpenCode's service refused %s %s with status %d", method, path, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxOpenCode)).Decode(into); err != nil {
		return fmt.Errorf("OpenCode's service answered %s %s with something that isn't JSON", method, path)
	}
	return nil
}

var loopback = &http.Client{
	Timeout:       10 * time.Second,
	Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Pair asks h's connected Remote Control server for a fresh one-time link to
// pair a phone or browser with.
func (w *Workspace) Pair(ctx context.Context, h Harness) (Pairing, error) {
	if !h.Pairs {
		return Pairing{}, fmt.Errorf("%s: %w", h.Name, ErrNoPairing)
	}
	if st := w.one(ctx, h); st.RemoteControl != "connected" {
		return Pairing{}, fmt.Errorf("%s: %w", h.Name, ErrNotConnected)
	}
	return pairOpenCode(ctx, w.HomeFS, loopback)
}
