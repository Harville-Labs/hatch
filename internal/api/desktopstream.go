package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/screen"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	MaxStreamsPerUser = 2
	MaxStreams        = 32
	StreamDuration    = time.Hour
	streamDialTimeout = 5 * time.Second
	streamAnswerWait  = 10 * time.Second
)

var (
	ErrStreamOrigin   = errors.New("a desktop stream must come from the web app's own page")
	ErrStreamUpgrade  = errors.New("a desktop stream is a WebSocket; send Connection: Upgrade and Upgrade: websocket")
	ErrTooManyStreams = fmt.Errorf("you have %d desktop streams open, or the API has %d; close one and try again", MaxStreamsPerUser, MaxStreams)
	ErrStreamAnswer   = errors.New("the desktop didn't accept the stream")
)

// streamHeaders are the only request headers a desktop sees, and the only
// answer headers the browser sees: never the session cookie, a token, or a
// cookie the workspace sets.
var (
	streamRequestHeaders = []string{"Connection", "Upgrade", "Sec-Websocket-Key", "Sec-Websocket-Version", "Sec-Websocket-Protocol"}
	streamAnswerHeaders  = []string{"Connection", "Upgrade", "Sec-Websocket-Accept", "Sec-Websocket-Protocol"}
)

// streams counts open desktop streams, per User and in all.
type streams struct {
	mu     sync.Mutex
	byUser map[workspace.Name]int
	total  int
}

func (s *streams) acquire(user workspace.Name) (release func(), ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byUser == nil {
		s.byUser = map[workspace.Name]int{}
	}
	if s.total >= MaxStreams || s.byUser[user] >= MaxStreamsPerUser {
		return nil, false
	}
	s.total++
	s.byUser[user]++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.total--
		s.byUser[user]--
		if s.byUser[user] == 0 {
			delete(s.byUser, user)
		}
	}, true
}

// sameOrigin reports whether a browser sent the request from a page this
// server served. A WebSocket handshake is a GET, which CrossOriginProtection
// lets through, so the stream checks Origin itself.
func sameOrigin(r *http.Request) bool {
	origin, err := url.Parse(r.Header.Get("Origin"))
	return err == nil && origin.Host != "" && strings.EqualFold(origin.Host, r.Host)
}

func isWebSocket(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket") &&
		strings.Contains(strings.ToLower(r.Header.Get("Connection")), "upgrade")
}

// desktopStream carries the noVNC client's WebSocket to the desktop sidecar
// of the caller's own workspace, which hands it to websockify on loopback.
// The workspace is untrusted: it gets no header but the handshake's, its
// answer must switch to WebSocket, and the stream ends after StreamDuration.
func (s *webServer) desktopStream(w http.ResponseWriter, r *http.Request, user workspace.Name) {
	switch {
	case !sameOrigin(r):
		writeJSONError(w, http.StatusForbidden, ErrStreamOrigin.Error())
		return
	case !isWebSocket(r):
		writeJSONError(w, http.StatusBadRequest, ErrStreamUpgrade.Error())
		return
	}
	release, ok := s.streams.acquire(user)
	if !ok {
		writeJSONError(w, http.StatusTooManyRequests, ErrTooManyStreams.Error())
		return
	}
	defer release()
	addr, err := s.service.Desktop(r.Context(), user, control.NameInput{Name: r.PathValue("name")})
	if err != nil {
		s.respond(w, http.StatusOK, nil, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), StreamDuration)
	defer cancel()
	s.desktopProxy(addr).ServeHTTP(w, r.WithContext(ctx))
}

func (s *webServer) desktopProxy(addr netip.AddrPort) *httputil.ReverseProxy {
	dial := s.web.DialDesktop
	if dial == nil {
		dial = (&net.Dialer{Timeout: streamDialTimeout}).DialContext
	}
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL = &url.URL{Scheme: "http", Host: addr.String(), Path: screen.VNCPath}
			pr.Out.Host = addr.String()
			pr.Out.Header = only(pr.Out.Header, streamRequestHeaders)
		},
		Transport: &http.Transport{
			Proxy:                 nil,
			DialContext:           dial,
			ResponseHeaderTimeout: streamAnswerWait,
			DisableKeepAlives:     true,
		},
		ModifyResponse: func(resp *http.Response) error {
			if resp.StatusCode != http.StatusSwitchingProtocols {
				return fmt.Errorf("%w: status %d", ErrStreamAnswer, resp.StatusCode)
			}
			resp.Header = only(resp.Header, streamAnswerHeaders)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			s.log.Debug("a desktop stream failed", "err", err)
			writeJSONError(w, http.StatusBadGateway, ErrStreamAnswer.Error())
		},
	}
}

func only(h http.Header, keep []string) http.Header {
	out := http.Header{}
	for _, name := range keep {
		if v := h.Values(name); len(v) > 0 {
			out[http.CanonicalHeaderKey(name)] = v
		}
	}
	return out
}
