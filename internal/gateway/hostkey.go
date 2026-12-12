package gateway

import (
	"context"
	"fmt"

	"github.com/tg123/sshpiper/libplugin"
	"golang.org/x/crypto/ssh"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

// VerifyHostKey checks the API's host key against the one it was given, and
// the host key the workspace named by conn's user
// presented against the key pinned on its Sandbox, pinning it if none is.
func (g *Gateway) VerifyHostKey(ctx context.Context, conn libplugin.ConnMetadata, wireKey []byte) error {
	err := g.verifyHostKey(ctx, conn, wireKey)
	g.Metrics.hostKey(targetOf(conn), err)
	return err
}

func (g *Gateway) verifyHostKey(ctx context.Context, conn libplugin.ConnMetadata, wireKey []byte) error {
	key, err := ssh.ParsePublicKey(wireKey)
	if err != nil {
		return fmt.Errorf("parse %s host key: %w", conn.User(), err)
	}
	if isAPI(conn) {
		return g.verifyAPIHostKey(key)
	}
	name, err := workspace.ParseName(conn.User())
	if err != nil {
		return err
	}
	obs, err := g.Sandboxes.Observe(ctx, name)
	if err != nil {
		return err
	}
	if !obs.Exists {
		return fmt.Errorf("workspace %s: %w", name, workspace.ErrNotFound)
	}
	learn, err := workspace.CheckHostKey(obs.HostKey, key)
	if err != nil {
		return fmt.Errorf("workspace %s: %w", name, err)
	}
	if learn {
		return g.Sandboxes.PinHostKey(ctx, name, workspace.HostKeyLine(key))
	}
	return nil
}
