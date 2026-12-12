package gateway

import (
	"context"
	"fmt"

	"github.com/tg123/sshpiper/libplugin"
	"golang.org/x/crypto/ssh"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

// VerifyHostKey checks the host key the workspace named by conn's user
// presented against the key pinned on its Sandbox, pinning it if none is.
func (g *Gateway) VerifyHostKey(ctx context.Context, conn libplugin.ConnMetadata, wireKey []byte) error {
	name, err := workspace.ParseName(conn.User())
	if err != nil {
		return err
	}
	key, err := ssh.ParsePublicKey(wireKey)
	if err != nil {
		return fmt.Errorf("parse workspace %s host key: %w", name, err)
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
