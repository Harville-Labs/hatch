package gateway_test

import (
	"context"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/tg123/sshpiper/libplugin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
)

func TestPluginOffersPublicKeyAuthOnlyAndVerifiesHostKeys(t *testing.T) {
	k := newKeys(t)
	g := k.gateway(&fakeSandboxes{}, time.Second)

	listener := bufconn.Listen(1 << 16)
	plugin, err := libplugin.NewFromGrpc(*g.PluginConfig(), grpc.NewServer(), listener)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = plugin.Serve() }()
	t.Cleanup(func() { _ = listener.Close() })

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	reply, err := libplugin.NewSshPiperPluginClient(conn).ListCallbacks(ctx, &libplugin.ListCallbackRequest{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"PublicKeyAuth", "VerifyHostKey", "PipeStart", "PipeError"}
	if got := reply.GetCallbacks(); !slices.Equal(got, want) {
		t.Fatalf("plugin registers callbacks %v, want only %v: public keys and host keys, and the pipe callbacks that count sessions", got, want)
	}
}
