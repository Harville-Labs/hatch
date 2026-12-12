package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/crypto/ssh"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

const handshakeTimeout = 30 * time.Second

var ErrUntrustedKey = errors.New("only the hatch gateway's upstream key may connect")

// SSHServer serves MCP over SSH sessions. It trusts one client key, the
// gateway's upstream key, and takes the caller from the SSH
// username the gateway sets.
type SSHServer struct {
	HostKey ssh.Signer
	Gateway ssh.PublicKey
	Service *Service
	Version string
	Log     *slog.Logger
}

func (s *SSHServer) config() *ssh.ServerConfig {
	config := &ssh.ServerConfig{
		PublicKeyCallback: func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if !bytes.Equal(key.Marshal(), s.Gateway.Marshal()) {
				return nil, ErrUntrustedKey
			}
			if _, err := workspace.ParseCaller(conn.User()); err != nil {
				return nil, err
			}
			return &ssh.Permissions{}, nil
		},
	}
	config.AddHostKey(s.HostKey)
	return config
}

// Serve accepts connections until ctx ends or l fails.
func (s *SSHServer) Serve(ctx context.Context, l net.Listener) error {
	config := s.config()
	go func() {
		<-ctx.Done()
		_ = l.Close()
	}()
	for {
		conn, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("accept: %w", err)
		}
		go s.handle(ctx, conn, config)
	}
}

func (s *SSHServer) handle(ctx context.Context, conn net.Conn, config *ssh.ServerConfig) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(handshakeTimeout))
	sconn, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		level := slog.LevelInfo
		if errors.Is(err, io.EOF) {
			level = slog.LevelDebug
		}
		s.Log.Log(ctx, level, "refused SSH connection", "remote", conn.RemoteAddr().String(), "err", err)
		return
	}
	defer sconn.Close()
	_ = conn.SetDeadline(time.Time{})
	go ssh.DiscardRequests(requests)
	caller, err := workspace.ParseCaller(sconn.User())
	if err != nil {
		return
	}
	for ch := range channels {
		if ch.ChannelType() != "session" {
			_ = ch.Reject(ssh.UnknownChannelType, "the hatch API serves only MCP sessions")
			continue
		}
		channel, reqs, err := ch.Accept()
		if err != nil {
			continue
		}
		go s.session(ctx, caller, channel, reqs)
	}
}

// session waits for a shell request, as `ssh -T hatch@<gateway>` sends, and
// then speaks MCP over the channel. It refuses commands, terminals and
// subsystems.
func (s *SSHServer) session(ctx context.Context, caller workspace.Caller, channel ssh.Channel, reqs <-chan *ssh.Request) {
	defer channel.Close()
	started := false
	for req := range reqs {
		ok := req.Type == "shell" && !started
		if req.WantReply {
			_ = req.Reply(ok, nil)
		}
		if !ok {
			if req.Type == "exec" || req.Type == "subsystem" {
				fmt.Fprintf(channel.Stderr(), "hatch: the hatch API takes no command; connect with `ssh -T hatch@<gateway>` and speak MCP on stdin\n")
				exit(channel, 2)
				return
			}
			continue
		}
		started = true
		go func() {
			for req := range reqs {
				if req.WantReply {
					_ = req.Reply(false, nil)
				}
			}
		}()
		s.serveMCP(ctx, caller, channel)
		return
	}
}

func (s *SSHServer) serveMCP(ctx context.Context, caller workspace.Caller, channel ssh.Channel) {
	if _, err := s.Service.Fleet.User(ctx, caller.User); err != nil {
		fmt.Fprintf(channel.Stderr(), "hatch: %v\n", err)
		exit(channel, 1)
		return
	}
	s.Log.Info("MCP session", "user", caller.User, "workspace", caller.Workspace)
	transport := &mcp.IOTransport{Reader: io.NopCloser(channel), Writer: closeWrite{channel}}
	err := s.Service.NewServer(caller, s.Version).Run(ctx, transport)
	if err != nil && !errors.Is(err, io.EOF) && ctx.Err() == nil {
		s.Log.Info("MCP session ended", "user", caller.User, "workspace", caller.Workspace, "err", err)
	}
	exit(channel, 0)
}

type closeWrite struct{ ssh.Channel }

func (c closeWrite) Close() error { return c.CloseWrite() }

func exit(channel ssh.Channel, status uint32) {
	_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
}
