package idler

import (
	"github.com/prometheus/client_golang/prometheus"
)

// Metrics counts the idler's rounds and suspensions. It has no workspace or
// owner label: the API's hatch_workspace_info says which workspaces sleep.
type Metrics struct {
	rounds      *prometheus.CounterVec
	lastRound   prometheus.Gauge
	suspensions *prometheus.CounterVec
	restarts    *prometheus.CounterVec
	unanswered  prometheus.Counter
}

func NewMetrics(r prometheus.Registerer) *Metrics {
	m := &Metrics{
		rounds: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "hatch_idler_rounds_total",
			Help: "Rounds the idler ran over every workspace, by result: ok, or error when it couldn't list them.",
		}, []string{"result"}),
		lastRound: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "hatch_idler_last_round_timestamp_seconds",
			Help: "When the idler last finished a round, as a Unix time.",
		}),
		suspensions: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "hatch_idler_suspensions_total",
			Help: "Workspaces the idler suspended for idleness, by result: suspended, or error when the patch failed.",
		}, []string{"result"}),
		restarts: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "hatch_idler_update_restarts_total",
			Help: "Steps of restarting unused workspaces onto new images, by step (suspend or resume) and result: ok, or error when the patch failed.",
		}, []string{"step", "result"}),
		unanswered: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "hatch_idler_unanswered_reports_total",
			Help: "Activity reports a workspace didn't answer, or answered badly; such a workspace keeps running.",
		}),
	}
	r.MustRegister(m.rounds, m.lastRound, m.suspensions, m.restarts, m.unanswered)
	for _, result := range []string{"ok", "error"} {
		m.rounds.WithLabelValues(result)
	}
	for _, result := range []string{"suspended", "error"} {
		m.suspensions.WithLabelValues(result)
	}
	for _, step := range []string{"suspend", "resume"} {
		for _, result := range []string{"ok", "error"} {
			m.restarts.WithLabelValues(step, result)
		}
	}
	return m
}

func result(err error, ok string) string {
	if err != nil {
		return "error"
	}
	return ok
}
