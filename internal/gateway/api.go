package gateway

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/tg123/sshpiper/libplugin"
	"golang.org/x/crypto/ssh"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

var ErrAPIHostKey = errors.New("the hatch API presented a host key other than the one in hatch-gateway-keys (api_host_key.pub); recreate the keys with scripts/create-keys.sh or fix the Secret")

// API is where the reserved username goes: the hatch API's SSH server, which
// trusts only the gateway's upstream key and serves MCP as the named User.
type API struct {
	Addr    string
	HostKey ssh.PublicKey
}

// connectAPI routes a login as the reserved user to the API, signed in as the
// one User whose sshKeys hold key, or as the owner of the one workspace whose
// MCP key it is.
func (g *Gateway) connectAPI(ctx context.Context, conn libplugin.ConnMetadata, key ssh.PublicKey) (*libplugin.Upstream, error) {
	grants, err := g.Sandboxes.Grants(ctx)
	if err != nil {
		return nil, fmt.Errorf("hatch API login: %w", err)
	}
	caller, err := grants.Caller(key)
	if err != nil {
		return nil, fmt.Errorf("hatch API login: %w", err)
	}
	g.sessions.accept(conn.UniqueID(), workspace.Session{Login: workspace.Reserved, Key: key, As: caller.String()})
	return &libplugin.Upstream{
		Uri:      "tcp://" + g.API.Addr,
		UserName: caller.String(),
		Auth:     libplugin.CreatePrivateKeyAuth(g.UpstreamKey),
	}, nil
}

func (g *Gateway) verifyAPIHostKey(key ssh.PublicKey) error {
	if !bytes.Equal(key.Marshal(), g.API.HostKey.Marshal()) {
		return ErrAPIHostKey
	}
	return nil
}

func isAPI(conn libplugin.ConnMetadata) bool {
	return conn.User() == string(workspace.Reserved)
}
