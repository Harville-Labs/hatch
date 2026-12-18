// Package hatch runs crew's tasks in hatch workspaces: it calls the task
// tools of a hatch API's MCP endpoint with a hatch API token, so the agents
// run on the owner's machines in the cluster instead of this one.
package hatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Harville-Labs/hatch/crew/task"
)

var ErrNoToken = errors.New("crew has no hatch API token: make one on hatch's Account page, then store it with `crew hatch login`")

// Backend calls hatch's MCP endpoint, such as https://hatch.example.com/mcp,
// as the User whose API token it holds. It connects on first use and again
// after a failure.
type Backend struct {
	Endpoint string
	Token    string
	Version  string
	HTTP     *http.Client

	mu      sync.Mutex
	session *mcp.ClientSession
}

type bearer struct {
	token string
	next  http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return b.next.RoundTrip(r)
}

func (b *Backend) connect(ctx context.Context) (*mcp.ClientSession, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.session != nil {
		return b.session, nil
	}
	if b.Token == "" {
		return nil, ErrNoToken
	}
	base := http.DefaultTransport
	if b.HTTP != nil && b.HTTP.Transport != nil {
		base = b.HTTP.Transport
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "crew", Version: b.Version}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             b.Endpoint,
		HTTPClient:           &http.Client{Transport: bearer{token: b.Token, next: base}},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("connect to hatch at %s: %w; check the URL and that the token is current with `crew doctor`", b.Endpoint, err)
	}
	b.session = session
	return session, nil
}

func (b *Backend) forget() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.session != nil {
		_ = b.session.Close()
		b.session = nil
	}
}

// call calls one of hatch's tools and decodes its structured answer.
func (b *Backend) call(ctx context.Context, tool string, in, out any) error {
	session, err := b.connect(ctx)
	if err != nil {
		return err
	}
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: in})
	if err != nil {
		b.forget()
		return fmt.Errorf("hatch %s: %w", tool, err)
	}
	if res.IsError {
		var msg []string
		for _, c := range res.Content {
			if t, ok := c.(*mcp.TextContent); ok {
				msg = append(msg, t.Text)
			}
		}
		return fmt.Errorf("hatch %s: %s", tool, task.Clean(strings.Join(msg, " "), task.MaxError))
	}
	data, err := json.Marshal(res.StructuredContent)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func (b *Backend) Start(ctx context.Context, in task.StartInput) (task.View, error) {
	var v task.View
	return v, b.call(ctx, "start_task", in, &v)
}

func (b *Backend) Get(ctx context.Context, in task.GetInput) (task.View, error) {
	var v task.View
	return v, b.call(ctx, "get_task", in, &v)
}

func (b *Backend) List(ctx context.Context, in task.ListInput) (task.List, error) {
	var l task.List
	return l, b.call(ctx, "list_tasks", in, &l)
}

func (b *Backend) Send(ctx context.Context, in task.SendInput) (task.View, error) {
	var v task.View
	return v, b.call(ctx, "send_task_message", in, &v)
}

func (b *Backend) Cancel(ctx context.Context, in task.IDInput) (task.View, error) {
	var v task.View
	return v, b.call(ctx, "cancel_task", in, &v)
}

// Check connects and lists tasks, to tell whether the URL and token work.
func (b *Backend) Check(ctx context.Context) error {
	_, err := b.List(ctx, task.ListInput{})
	return err
}
