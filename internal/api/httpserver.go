package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/Harville-Labs/hatch/crew/install"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	MaxRequestBody    = 1 << 20
	maxHeaderBytes    = 64 << 10
	readHeaderTimeout = 10 * time.Second
	idleTimeout       = 2 * time.Minute
	sessionTimeout    = 30 * time.Minute
	metadataPath      = "/.well-known/oauth-protected-resource"
)

var errUnmapped = fmt.Errorf("%w: no User maps this identity", auth.ErrInvalidToken)

// Verifier checks a bearer token. It returns an error wrapping
// auth.ErrInvalidToken for a token it refuses.
type Verifier interface {
	Verify(ctx context.Context, raw string) (Token, error)
}

// HTTPServer serves MCP over Streamable HTTP to callers with a bearer token
// from Issuer, as the User whose spec.oidc names the token's identity. It is
// an OAuth resource server only: it checks tokens and issues none.
type HTTPServer struct {
	// Resource is the MCP endpoint's public URL, such as
	// https://hatch.example.com/mcp. Clients use it as the OAuth resource.
	Resource string
	Issuer   string
	Verifier Verifier
	Service  *Service
	Version  string
	Log      *slog.Logger
	// Web, when set, serves the browser app on every other path.
	Web *Web
}

// Handler serves the MCP endpoint at Resource's path and its protected
// resource metadata (RFC 9728) under /.well-known/oauth-protected-resource.
func (s *HTTPServer) Handler() (http.Handler, error) {
	resource, err := url.Parse(s.Resource)
	if err != nil || resource.Scheme == "" || resource.Host == "" || resource.Path == "" || resource.Path == "/" {
		return nil, fmt.Errorf("the MCP endpoint URL %q must be absolute with a path, such as https://hatch.example.com/mcp", s.Resource)
	}
	metadata := auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource:               s.Resource,
		AuthorizationServers:   []string{s.Issuer},
		BearerMethodsSupported: []string{"header"},
		ResourceName:           "hatch",
	})
	metadataURL := resource.Scheme + "://" + resource.Host + metadataPath + resource.Path
	mcpHandler := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		return s.Service.NewServer(workspace.Caller{User: workspace.Name(auth.TokenInfoFromContext(r.Context()).UserID)}, s.Version)
	}, &mcp.StreamableHTTPOptions{SessionTimeout: sessionTimeout})
	bearer := auth.RequireBearerToken(s.verify, &auth.RequireBearerTokenOptions{ResourceMetadataURL: metadataURL})

	script := installScript(s.Version, resource.Scheme+"://"+resource.Host, s.Log)
	mux := http.NewServeMux()
	mux.Handle("GET /install", script)
	mux.Handle("GET /grok", script)
	mux.Handle(metadataPath, metadata)
	mux.Handle(metadataPath+resource.Path, metadata)
	mux.Handle(resource.Path, bearer(mcpHandler))
	if s.Web != nil {
		web, err := s.Web.handler(resource, s.Service, s.Verifier, s.Log)
		if err != nil {
			return nil, err
		}
		mux.Handle("/", web)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, MaxRequestBody)
		mux.ServeHTTP(w, r)
	}), nil
}

// installScript serves crew's install script, pinned to this hatch's version
// and pointed at it, to anyone: it holds nothing per User or secret.
// When it can't be pinned, it answers 503 and the rest of the API still runs.
func installScript(version, origin string, log *slog.Logger) http.Handler {
	script, err := install.Render(version, origin)
	if err != nil {
		log.Warn("not serving crew's install script", "err", err)
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "this hatch can't serve crew's install script: "+err.Error(), http.StatusServiceUnavailable)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = io.WriteString(w, script)
	})
}

// identify verifies raw and maps its identity to the one User it names. It
// wraps auth.ErrInvalidToken for a token it refuses, and errUnmapped as well
// when no User or several map the identity.
func identify(ctx context.Context, v Verifier, fleet Fleet, raw string) (workspace.Name, Token, error) {
	token, err := v.Verify(ctx, raw)
	if err != nil {
		return "", Token{}, err
	}
	name, err := fleet.IdentityOwner(ctx, token.Identity)
	if errors.Is(err, workspace.ErrIdentityNotMapped) || errors.Is(err, workspace.ErrIdentityShared) {
		return "", Token{}, fmt.Errorf("%w: %w", errUnmapped, err)
	}
	return name, token, err
}

// verify maps a bearer token to its User. Every refusal gives the client the
// same answer, so it can't tell a bad signature from an unmapped identity;
// the reason goes to the debug log, without the token.
func (s *HTTPServer) verify(ctx context.Context, raw string, _ *http.Request) (*auth.TokenInfo, error) {
	name, expiry, err := s.Service.bearerCaller(ctx, s.Verifier, raw)
	if err == nil {
		if expiry.IsZero() {
			expiry = s.Service.Now().Add(sessionTimeout)
		}
		return &auth.TokenInfo{UserID: string(name), Expiration: expiry}, nil
	}
	s.Service.Metrics.refusedToken(err)
	if errors.Is(err, auth.ErrInvalidToken) {
		s.Log.Debug("refused bearer token", "err", err)
		return nil, auth.ErrInvalidToken
	}
	s.Log.Error("couldn't check a bearer token", "err", err)
	return nil, errors.New("the hatch API couldn't check the token; try again later")
}

// Serve serves Handler on l until ctx ends.
func (s *HTTPServer) Serve(ctx context.Context, l net.Listener) error {
	handler, err := s.Handler()
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
		ErrorLog:          slog.NewLogLogger(s.Log.Handler(), slog.LevelDebug),
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	if err := server.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
