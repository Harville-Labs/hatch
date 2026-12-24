package proxy

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/Harville-Labs/hatch/internal/egress"
)

const (
	identityTTL   = 2 * time.Second
	failureTTL    = 500 * time.Millisecond
	lookupTimeout = 3 * time.Second
	unknownTries  = 4
	maxIdentities = 4096
)

type identity struct {
	workspace egress.Workspace
	err       error
	until     time.Time
}

type identities struct {
	lookup  Identify
	flights singleflight.Group

	mu    sync.Mutex
	known map[netip.Addr]identity
}

func (i *identities) get(ctx context.Context, addr netip.Addr) (egress.Workspace, error) {
	if known, ok := i.cached(addr); ok {
		return known.workspace, known.err
	}
	flight := i.flights.DoChan(addr.String(), func() (any, error) {
		return i.read(context.WithoutCancel(ctx), addr), nil
	})
	select {
	case <-ctx.Done():
		return egress.Workspace{}, ctx.Err()
	case result := <-flight:
		found := result.Val.(identity)
		return found.workspace, found.err
	}
}

func (i *identities) cached(addr netip.Addr) (identity, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	known, ok := i.known[addr]
	return known, ok && time.Now().Before(known.until)
}

func (i *identities) read(ctx context.Context, addr netip.Addr) identity {
	if known, ok := i.cached(addr); ok {
		return known
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	found := identity{until: time.Now().Add(identityTTL)}
	if found.workspace, found.err = i.lookup(ctx, addr); found.err != nil {
		found = identity{err: found.err, until: time.Now().Add(failureTTL)}
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.known == nil || len(i.known) >= maxIdentities {
		i.known = map[netip.Addr]identity{}
	}
	i.known[addr] = found
	return found
}

func (i *identities) await(ctx context.Context, addr netip.Addr) (egress.Workspace, error) {
	for try := 1; ; try++ {
		w, err := i.get(ctx, addr)
		if !errors.Is(err, ErrUnknown) || try == unknownTries {
			return w, err
		}
		select {
		case <-ctx.Done():
			return egress.Workspace{}, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}
