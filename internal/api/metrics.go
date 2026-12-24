package api

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/prometheus/client_golang/prometheus"

	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const inventoryTimeout = 10 * time.Second

// Metrics counts the API's tool calls and token refusals. Labels hold tool
// names the server registered, results and refusal reasons: never a token, an
// identity or a tool's arguments.
type Metrics struct {
	toolCalls     *prometheus.CounterVec
	tokenRefusals *prometheus.CounterVec
	starts        *prometheus.HistogramVec
}

func NewMetrics(r prometheus.Registerer) *Metrics {
	m := &Metrics{
		toolCalls: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "hatch_api_tool_calls_total",
			Help: "MCP tool calls, by tool and result: ok or error. A tool the server doesn't have counts as unknown.",
		}, []string{"tool", "result"}),
		tokenRefusals: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "hatch_api_http_token_refusals_total",
			Help: "Bearer tokens the HTTP endpoint refused, by reason: invalid (signature, issuer, audience or expiry), unmapped (no User or several map the identity) or error (the API couldn't check it).",
		}, []string{"reason"}),
		starts: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "hatch_api_workspace_start_duration_seconds",
			Help:    "Time from asking for a workspace until it is ready, by source: new (create_workspace) or pool (request_workspace), and result: ready, timeout or error.",
			Buckets: []float64{0.25, 0.5, 1, 2, 3, 5, 8, 13, 20, 30, 60, 120, 300, 600},
		}, []string{"source", "result"}),
	}
	r.MustRegister(m.toolCalls, m.tokenRefusals, m.starts)
	m.starts.WithLabelValues("new", "ready")
	m.starts.WithLabelValues("pool", "ready")
	for _, reason := range []string{"invalid", "unmapped", "error"} {
		m.tokenRefusals.WithLabelValues(reason)
	}
	return m
}

func (m *Metrics) countToolCalls(known map[string]bool) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			call, ok := req.(*mcp.CallToolRequest)
			if !ok {
				return next(ctx, method, req)
			}
			tool := "unknown"
			if known[call.Params.Name] {
				tool = call.Params.Name
			}
			res, err := next(ctx, method, req)
			result := "ok"
			if r, _ := res.(*mcp.CallToolResult); err != nil || r == nil || r.IsError {
				result = "error"
			}
			m.toolCalls.WithLabelValues(tool, result).Inc()
			return res, err
		}
	}
}

func (m *Metrics) started(source string, since time.Time, err error) {
	if m == nil {
		return
	}
	result := "ready"
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, sandbox.ErrUnclaimed):
		result = "timeout"
	case err != nil:
		result = "error"
	}
	m.starts.WithLabelValues(source, result).Observe(time.Since(since).Seconds())
}

const startTimeout = 10 * time.Minute

func (s *Service) timeStart(ctx context.Context, source string, started *agentsv1beta1.Sandbox, since time.Time) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), startTimeout)
	defer cancel()
	ready := false
	err := s.Fleet.AwaitSandbox(ctx, workspace.Name(started.Name), func(sb *agentsv1beta1.Sandbox) bool {
		state := control.State(sb)
		ready = sb.UID == started.UID && state == control.StateRunning
		return ready || sb.UID != started.UID || state != control.StateStarting
	})
	if err == nil && !ready || errors.Is(err, workspace.ErrNotFound) {
		return
	}
	s.Metrics.started(source, since, err)
}

func (m *Metrics) refusedToken(err error) {
	reason := "error"
	switch {
	case errors.Is(err, errUnmapped):
		reason = "unmapped"
	case errors.Is(err, auth.ErrInvalidToken):
		reason = "invalid"
	}
	m.tokenRefusals.WithLabelValues(reason).Inc()
}

// Inventory reports every User's workspaces, quota and builds at each scrape,
// from control.Census.
type Inventory struct {
	Service *Service
	Log     *slog.Logger
}

var (
	inventoryUp   = prometheus.NewDesc("hatch_inventory_up", "1 when the API listed Users, workspaces and builds for this scrape, 0 when it couldn't.", nil, nil)
	workspaceInfo = prometheus.NewDesc("hatch_workspace_info", "One series per workspace, with its owner (empty when no User owns it), state and size.", []string{"workspace", "owner", "state", "size"}, nil)
	quotaLimit    = prometheus.NewDesc("hatch_quota_limit", "Each User's quota, by resource: workspaces, cpu (cores), memory and storage (bytes), and gpu.", []string{"owner", "resource"}, nil)
	quotaUsed     = prometheus.NewDesc("hatch_quota_used", "What each User's workspaces count against the quota, summed as quota enforcement sums them, by resource.", []string{"owner", "resource"}, nil)
	builds        = prometheus.NewDesc("hatch_builds", "Image builds Kubernetes still keeps (an hour after they finish), by owner and state: running, succeeded or failed.", []string{"owner", "state"}, nil)
)

func (Inventory) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{inventoryUp, workspaceInfo, quotaLimit, quotaUsed, builds} {
		ch <- d
	}
}

func (i Inventory) Collect(ch chan<- prometheus.Metric) {
	census, err := i.census()
	if err != nil {
		i.Log.Error("list the inventory for metrics", "err", err)
		ch <- prometheus.MustNewConstMetric(inventoryUp, prometheus.GaugeValue, 0)
		return
	}
	ch <- prometheus.MustNewConstMetric(inventoryUp, prometheus.GaugeValue, 1)
	for _, w := range census.Workspaces {
		ch <- prometheus.MustNewConstMetric(workspaceInfo, prometheus.GaugeValue, 1, w.Name, w.Owner, w.State, w.Size)
	}
	for _, u := range census.Users {
		q := u.Quota
		for _, r := range []struct {
			name        string
			limit, used float64
		}{
			{"workspaces", float64(q.Workspaces), float64(u.Used.Workspaces)},
			{"cpu", q.CPU.AsApproximateFloat64(), u.Used.CPU.AsApproximateFloat64()},
			{"memory", q.Memory.AsApproximateFloat64(), u.Used.Memory.AsApproximateFloat64()},
			{"storage", q.Storage.AsApproximateFloat64(), u.Used.Storage.AsApproximateFloat64()},
			{"gpu", float64(q.GPU), float64(u.Used.GPU)},
		} {
			ch <- prometheus.MustNewConstMetric(quotaLimit, prometheus.GaugeValue, r.limit, u.Name, r.name)
			ch <- prometheus.MustNewConstMetric(quotaUsed, prometheus.GaugeValue, r.used, u.Name, r.name)
		}
	}
	for k, n := range census.Builds {
		ch <- prometheus.MustNewConstMetric(builds, prometheus.GaugeValue, float64(n), k.Owner, k.State)
	}
}

func (i Inventory) census() (control.Census, error) {
	ctx, cancel := context.WithTimeout(context.Background(), inventoryTimeout)
	defer cancel()
	s := i.Service
	users, err := s.Fleet.Users(ctx)
	if err != nil {
		return control.Census{}, err
	}
	sandboxes, err := s.Fleet.Workspaces(ctx)
	if err != nil {
		return control.Census{}, err
	}
	jobs, err := s.Builds.All(ctx)
	if err != nil {
		return control.Census{}, err
	}
	return s.Config.Census(users, sandboxes, jobs), nil
}
