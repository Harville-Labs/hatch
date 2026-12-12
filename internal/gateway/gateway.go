package gateway

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"time"

	"github.com/tg123/sshpiper/libplugin"
	"golang.org/x/crypto/ssh"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	UpstreamUser = "hatch"
	UpstreamPort = 2222

	DefaultWakeTimeout = 90 * time.Second
)

var (
	ErrWakeTimeout = errors.New("workspace did not become ready in time")
	ErrUnproven    = errors.New("workspace is asleep and wakes only after the client signs with its key")
)

type Sandboxes interface {
	Observe(ctx context.Context, name workspace.Name) (workspace.Observation, error)
	Resume(ctx context.Context, name workspace.Name) error
	Await(ctx context.Context, name workspace.Name, done func(workspace.Observation) bool) (workspace.Observation, error)
	PinHostKey(ctx context.Context, name workspace.Name, line string) error
	KeyCaller(ctx context.Context, key ssh.PublicKey) (workspace.Caller, error)
}

type Gateway struct {
	Sandboxes   Sandboxes
	WakeTimeout time.Duration
	UpstreamKey []byte
	API         API
	Metrics     *Metrics

	offers offers
}

func (g *Gateway) PluginConfig() *libplugin.SshPiperPluginConfig {
	return &libplugin.SshPiperPluginConfig{
		PublicKeyCallback: func(conn libplugin.ConnMetadata, key []byte) (*libplugin.Upstream, error) {
			return g.Connect(context.Background(), conn, key)
		},
		VerifyHostKeyCallback: func(conn libplugin.ConnMetadata, _, _ string, key []byte) error {
			return g.VerifyHostKey(context.Background(), conn, key)
		},
		PipeStartCallback: g.Metrics.pipeStarted,
		PipeErrorCallback: g.Metrics.pipeEnded,
	}
}

// Connect routes one public key offer, and counts it as a login or a refusal.
func (g *Gateway) Connect(ctx context.Context, conn libplugin.ConnMetadata, wireKey []byte) (*libplugin.Upstream, error) {
	up, err := g.connect(ctx, conn, wireKey)
	g.Metrics.login(targetOf(conn), err)
	return up, err
}

func (g *Gateway) connect(ctx context.Context, conn libplugin.ConnMetadata, wireKey []byte) (*libplugin.Upstream, error) {
	proven := g.offers.repeated(conn, wireKey)
	key, err := ssh.ParsePublicKey(wireKey)
	if err != nil {
		return nil, fmt.Errorf("parse client public key: %w", err)
	}
	if isAPI(conn) {
		return g.connectAPI(ctx, key)
	}
	name, err := workspace.ParseName(conn.User())
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, g.WakeTimeout)
	defer cancel()

	ip, err := g.wake(ctx, name, workspace.Login{Key: key, Proven: proven})
	if errors.Is(err, context.DeadlineExceeded) {
		return nil, fmt.Errorf("workspace %s after %s: %w", name, g.WakeTimeout, ErrWakeTimeout)
	}
	if err != nil {
		return nil, err
	}
	return g.upstream(ip), nil
}

func (g *Gateway) wake(ctx context.Context, name workspace.Name, login workspace.Login) (_ netip.Addr, err error) {
	obs, err := g.Sandboxes.Observe(ctx, name)
	if err != nil {
		return netip.Addr{}, err
	}
	action := workspace.Decide(obs, login)
	if _, ok := action.(workspace.Resume); ok {
		defer func(started time.Time) { g.Metrics.woke(started, err) }(time.Now())
		if err := g.Sandboxes.Resume(ctx, name); err != nil {
			return netip.Addr{}, err
		}
	}
	if !workspace.Settled(action) {
		obs, err = g.Sandboxes.Await(ctx, name, func(o workspace.Observation) bool {
			return workspace.Settled(workspace.Decide(o, login))
		})
		if err != nil {
			return netip.Addr{}, err
		}
		action = workspace.Decide(obs, login)
	}
	switch a := action.(type) {
	case workspace.Connect:
		return a.PodIP, nil
	case workspace.Prove:
		return netip.Addr{}, fmt.Errorf("workspace %s: %w", name, ErrUnproven)
	case workspace.Refuse:
		return netip.Addr{}, fmt.Errorf("workspace %s: %w", name, a.Err)
	default:
		return netip.Addr{}, fmt.Errorf("workspace %s: unsettled action %T after waiting", name, a)
	}
}

func (g *Gateway) upstream(ip netip.Addr) *libplugin.Upstream {
	addr := net.JoinHostPort(ip.String(), strconv.Itoa(UpstreamPort))
	return &libplugin.Upstream{
		Uri:      "tcp://" + addr,
		UserName: UpstreamUser,
		Auth:     libplugin.CreatePrivateKeyAuth(g.UpstreamKey),
	}
}
