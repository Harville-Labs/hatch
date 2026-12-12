package gateway

import (
	"context"
	"errors"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/tg123/sshpiper/libplugin"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	targetWorkspace = "workspace"
	targetAPI       = "api"
)

// refusalReasons names why a login was refused, most specific first. A label
// value must come from this table, never from the error's text.
var refusalReasons = []struct {
	err    error
	reason string
}{
	{ErrUnproven, "unproven"},
	{ErrWakeTimeout, "wake_timeout"},
	{workspace.ErrInvalidName, "invalid_name"},
	{workspace.ErrNotFound, "not_found"},
	{workspace.ErrNotWorkspace, "not_workspace"},
	{workspace.ErrNoOwner, "no_owner"},
	{workspace.ErrOwnerNotFound, "owner_not_found"},
	{workspace.ErrKeyNotAuthorized, "key_not_authorized"},
	{workspace.ErrKeyShared, "key_shared"},
	{workspace.ErrExpired, "expired"},
}

func refusalReason(err error) string {
	for _, r := range refusalReasons {
		if errors.Is(err, r.err) {
			return r.reason
		}
	}
	return "error"
}

// Metrics counts the gateway's logins, wakes and sessions. Its labels are a
// target, a refusal reason or a wake result: never a user, key or address.
type Metrics struct {
	logins          *prometheus.CounterVec
	refusals        *prometheus.CounterVec
	wakes           *prometheus.HistogramVec
	sessions        *prometheus.GaugeVec
	hostKeyRefusals *prometheus.CounterVec
}

func NewMetrics(r prometheus.Registerer) *Metrics {
	m := &Metrics{
		logins: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "hatch_gateway_logins_total",
			Help: "Logins the gateway routed upstream, by target: workspace or api.",
		}, []string{"target"}),
		refusals: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "hatch_gateway_login_refusals_total",
			Help: "Public key offers the gateway refused, by target and reason. unproven is the normal first step of a login to a suspended workspace.",
		}, []string{"target", "reason"}),
		wakes: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "hatch_gateway_wake_duration_seconds",
			Help:    "Time from resuming a suspended workspace to the login settling, by result: ready, timeout or error.",
			Buckets: []float64{1, 2.5, 5, 10, 15, 20, 30, 45, 60, 90, 120},
		}, []string{"result"}),
		sessions: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "hatch_gateway_sessions",
			Help: "SSH connections the gateway is piping now, by target.",
		}, []string{"target"}),
		hostKeyRefusals: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "hatch_gateway_host_key_refusals_total",
			Help: "Upstream host keys the gateway refused, by target.",
		}, []string{"target"}),
	}
	r.MustRegister(m.logins, m.refusals, m.wakes, m.sessions, m.hostKeyRefusals)
	for _, target := range []string{targetWorkspace, targetAPI} {
		m.logins.WithLabelValues(target)
		m.sessions.WithLabelValues(target)
		m.hostKeyRefusals.WithLabelValues(target)
		m.refusals.WithLabelValues(target, "error")
		for _, r := range refusalReasons {
			m.refusals.WithLabelValues(target, r.reason)
		}
	}
	for _, result := range []string{"ready", "timeout", "error"} {
		m.wakes.WithLabelValues(result)
	}
	return m
}

func (m *Metrics) login(target string, err error) {
	if err != nil {
		m.refusals.WithLabelValues(target, refusalReason(err)).Inc()
		return
	}
	m.logins.WithLabelValues(target).Inc()
}

func (m *Metrics) woke(started time.Time, err error) {
	result := "ready"
	switch {
	case errors.Is(err, ErrWakeTimeout), errors.Is(err, context.DeadlineExceeded):
		result = "timeout"
	case err != nil:
		result = "error"
	}
	m.wakes.WithLabelValues(result).Observe(time.Since(started).Seconds())
}

func (m *Metrics) hostKey(target string, err error) {
	if err != nil {
		m.hostKeyRefusals.WithLabelValues(target).Inc()
	}
}

func (m *Metrics) pipeStarted(conn libplugin.ConnMetadata) {
	m.sessions.WithLabelValues(targetOf(conn)).Inc()
}

func (m *Metrics) pipeEnded(conn libplugin.ConnMetadata, _ error) {
	m.sessions.WithLabelValues(targetOf(conn)).Dec()
}

func targetOf(conn libplugin.ConnMetadata) string {
	if isAPI(conn) {
		return targetAPI
	}
	return targetWorkspace
}
