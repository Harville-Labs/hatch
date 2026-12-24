package proxy

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"time"

	"github.com/Harville-Labs/hatch/internal/egress"
)

const (
	identityTTL   = 2 * time.Second
	unknownTries  = 4
	maxIdentities = 4096
)

type identity struct {
	workspace egress.Workspace
	read      time.Time
}

type identities struct {
	lookup Identify

	mu    sync.Mutex
	known map[netip.Addr]identity
}

func (i *identities) get(ctx context.Context, addr netip.Addr) (egress.Workspace, error) {
	i.mu.Lock()
	known, ok := i.known[addr]
	i.mu.Unlock()
	if ok && time.Since(known.read) < identityTTL {
		return known.workspace, nil
	}
	read := time.Now()
	w, err := i.lookup(ctx, addr)
	if err != nil {
		return egress.Workspace{}, err
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.known == nil || len(i.known) >= maxIdentities {
		i.known = map[netip.Addr]identity{}
	}
	i.known[addr] = identity{w, read}
	return w, nil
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
