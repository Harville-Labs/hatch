package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/netip"
	"time"

	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/screen"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	maxScreenshot   = 16 << 20
	maxScreenPixels = 4096
)

var (
	ErrNoDesktop  = errors.New("it has no desktop; create a workspace with desktop set to use one")
	ErrNotRunning = errors.New("it isn't running; wake_workspace starts it")
	ErrScreenshot = errors.New("the desktop sent no usable screenshot")
)

// Screens fetches a desktop's screenshot from its pod.
type Screens interface {
	Screenshot(ctx context.Context, addr netip.AddrPort) ([]byte, error)
}

// Screenshot returns the PNG of the caller's workspace desktop.
func (s *Service) Screenshot(ctx context.Context, caller workspace.Name, in control.NameInput) ([]byte, error) {
	addr, err := s.Desktop(ctx, caller, in)
	if err != nil {
		return nil, err
	}
	return s.Screens.Screenshot(ctx, addr)
}

// Desktop returns where the desktop sidecar of the caller's running
// workspace serves screenshots and its VNC stream.
func (s *Service) Desktop(ctx context.Context, caller workspace.Name, in control.NameInput) (netip.AddrPort, error) {
	sb, err := s.owned(ctx, caller, in.Name)
	if err != nil {
		return netip.AddrPort{}, err
	}
	if !control.Desktop.In(sb) {
		return netip.AddrPort{}, fmt.Errorf("workspace %s: %w", sb.Name, ErrNoDesktop)
	}
	if sb.Spec.OperatingMode == agentsv1beta1.SandboxOperatingModeSuspended {
		return netip.AddrPort{}, fmt.Errorf("workspace %s: %w", sb.Name, ErrNotRunning)
	}
	ip, err := s.Fleet.PodIP(ctx, sb)
	if err != nil {
		return netip.AddrPort{}, err
	}
	return netip.AddrPortFrom(ip, screen.Port), nil
}

// HTTPScreens reads screenshots from the desktop sidecar. The workspace is
// untrusted and can serve anything on that port, so the answer is bounded in
// time and size, must be a PNG of a plausible screen, and redirects and
// proxies are refused.
func HTTPScreens(timeout time.Duration) Screens {
	return httpScreens{client: &http.Client{
		Timeout:       timeout,
		Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

type httpScreens struct{ client *http.Client }

func (h httpScreens) Screenshot(ctx context.Context, addr netip.AddrPort) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr.String()+"/screenshot", nil)
	if err != nil {
		return nil, err
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("reach the desktop: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("%w: status %d: %s", ErrScreenshot, resp.StatusCode, bytes.TrimSpace(msg))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxScreenshot+1))
	if err != nil {
		return nil, fmt.Errorf("read the screenshot: %w", err)
	}
	if len(data) > maxScreenshot {
		return nil, fmt.Errorf("%w: larger than %d bytes", ErrScreenshot, maxScreenshot)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrScreenshot, err)
	}
	if cfg.Width > maxScreenPixels || cfg.Height > maxScreenPixels {
		return nil, fmt.Errorf("%w: %dx%d is larger than %dx%d", ErrScreenshot, cfg.Width, cfg.Height, maxScreenPixels, maxScreenPixels)
	}
	return data, nil
}
