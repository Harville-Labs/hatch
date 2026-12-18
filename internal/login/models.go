package login

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

// ProbeState is what a workspace learned when it asked a model server for its
// models.
type ProbeState string

const (
	Reachable   ProbeState = "reachable"
	Unreachable ProbeState = "unreachable"
	KeyRefused  ProbeState = "refused"
	NotOpenAI   ProbeState = "invalid"

	// ProbeKeyEnv holds the API key a model probe sends, when it has one.
	ProbeKeyEnv = "HATCH_MODEL_KEY"
	// ProbeTimeout bounds a model probe, so a server the network drops
	// packets to is reported unreachable instead of hanging.
	ProbeTimeout = 10 * time.Second

	maxModelID      = 256
	maxProbeResult  = 4096
	maxModelsAnswer = 4 << 20
)

// ModelProbe is a model probe's result, which its pod writes as its
// termination message. More counts the models left out to fit it.
type ModelProbe struct {
	State   ProbeState `json:"state"`
	Models  []string   `json:"models,omitempty"`
	More    int        `json:"more,omitempty"`
	Message string     `json:"message,omitempty"`
}

// ProbeClient doesn't follow redirects: a model server that redirects its
// model list, often to a sign-in page, is one OpenCode can't use either.
var ProbeClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

var ErrProbe = errors.New("the model probe's pod answered with something that isn't a probe result")

// ValidModelID reports whether s could be a model's ID: printable, with no
// spaces, and short.
func ValidModelID(s string) bool {
	return s != "" && len(s) <= maxModelID && utf8.ValidString(s) && strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || !unicode.IsPrint(r)
	}) < 0
}

// ProbeModels asks the OpenAI-compatible server at baseURL for its models,
// as a workspace would, and says plainly why it couldn't.
func ProbeModels(ctx context.Context, client *http.Client, baseURL, key string) ModelProbe {
	ctx, cancel := context.WithTimeout(ctx, ProbeTimeout)
	defer cancel()
	target := strings.TrimRight(baseURL, "/") + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return ModelProbe{State: NotOpenAI, Message: "the base URL isn't a URL: " + err.Error()}
	}
	req.Header.Set("Accept", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := client.Do(req)
	if err != nil {
		return ModelProbe{State: Unreachable, Message: unreachable(req.URL, err)}
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		if key == "" {
			return ModelProbe{State: KeyRefused, Message: fmt.Sprintf("%s answered %s: it wants an API key. Add the server again with its key.", target, resp.Status)}
		}
		return ModelProbe{State: KeyRefused, Message: fmt.Sprintf("%s answered %s: it refused the API key. Add the server again with the right key.", target, resp.Status)}
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return ModelProbe{State: NotOpenAI, Message: fmt.Sprintf("%s answered %s, a redirect to %s. A server behind a sign-in page can't serve agents; use an address that answers /v1/models itself.", target, resp.Status, shortURL(resp.Header.Get("Location")))}
	case resp.StatusCode != http.StatusOK:
		return ModelProbe{State: NotOpenAI, Message: fmt.Sprintf("%s answered %s. The base URL is the prefix of /models and /chat/completions, and usually ends in /v1.", target, resp.Status)}
	}
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxModelsAnswer)).Decode(&list); err != nil || list.Data == nil {
		return ModelProbe{State: NotOpenAI, Message: fmt.Sprintf("%s answered, but not with an OpenAI model list. Check that the base URL ends in /v1.", target)}
	}
	var models []string
	for _, m := range list.Data {
		if ValidModelID(m.ID) && !slices.Contains(models, m.ID) {
			models = append(models, m.ID)
		}
	}
	slices.Sort(models)
	if len(models) == 0 {
		return ModelProbe{State: Reachable, Message: fmt.Sprintf("%s lists no models. Load one on the server, then check again.", target)}
	}
	return ModelProbe{State: Reachable, Models: models}
}

const listIt = "If the server is in the cluster or on a private network, your administrator must list it in the chart's isolation.modelEndpoints."

func unreachable(u *url.URL, err error) string {
	at := u.Host
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	switch {
	case errors.As(err, &dns):
		return fmt.Sprintf("%s doesn't resolve from a workspace. Check the name, or use the server's address.", u.Hostname())
	case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
		return fmt.Sprintf("Workspaces can't reach %s: it didn't answer within %s. %s", at, ProbeTimeout, listIt)
	case errors.Is(err, syscall.ECONNREFUSED):
		return fmt.Sprintf("%s refused the connection. Check the port, and that the server is running. A NetworkPolicy refuses it too: %s", at, listIt)
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return fmt.Sprintf("Workspaces have no route to %s. %s", at, listIt)
	case errors.As(err, &cert):
		return fmt.Sprintf("%s's TLS certificate isn't trusted from a workspace: %s", at, cert.Err.Error())
	case errors.As(err, &record):
		return fmt.Sprintf("%s doesn't speak TLS on that port. Try http:// instead of https://.", at)
	}
	return fmt.Sprintf("Workspaces can't reach %s: %s", at, err.Error())
}

func shortURL(s string) string {
	if len(s) > 120 {
		return s[:120] + "…"
	}
	return s
}

func isTimeout(err error) bool {
	var t interface{ Timeout() bool }
	return errors.As(err, &t) && t.Timeout()
}

// Encode is p as its pod's termination message, which Kubernetes keeps only
// to 4096 bytes: the models that fit, and how many more there were.
func (p ModelProbe) Encode() []byte {
	p.Message = shorten(p.Message)
	all := len(p.Models) + p.More
	for {
		p.More = all - len(p.Models)
		out, err := json.Marshal(p)
		if err == nil && len(out) <= maxProbeResult {
			return out
		}
		p.Models = p.Models[:len(p.Models)/2]
	}
}

// ParseModelProbe reads a probe's termination message, which the API treats
// as hostile: a state from the table, model IDs ValidModelID accepts, and a
// short message.
func ParseModelProbe(raw string) (ModelProbe, error) {
	var p ModelProbe
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if len(raw) > maxProbeResult || dec.Decode(&p) != nil {
		return ModelProbe{}, ErrProbe
	}
	switch p.State {
	case Reachable, Unreachable, KeyRefused, NotOpenAI:
	default:
		return ModelProbe{}, fmt.Errorf("%w: state %q", ErrProbe, p.State)
	}
	if p.More < 0 || len(p.Message) > maxMessage || strings.IndexFunc(p.Message, unicode.IsControl) >= 0 {
		return ModelProbe{}, fmt.Errorf("%w: the message isn't one short line", ErrProbe)
	}
	if slices.ContainsFunc(p.Models, func(m string) bool { return !ValidModelID(m) }) {
		return ModelProbe{}, fmt.Errorf("%w: a model ID isn't short printable text", ErrProbe)
	}
	return p, nil
}
