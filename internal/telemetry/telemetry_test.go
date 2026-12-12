package telemetry_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/Harville-Labs/hatch/internal/telemetry"
)

func TestLoggerWritesJSONAtTheGivenLevel(t *testing.T) {
	var out bytes.Buffer
	config, err := telemetry.ParseLog("json", "warn")
	if err != nil {
		t.Fatal(err)
	}
	log := config.Logger(&out)
	log.Info("dropped")
	log.Warn("kept", "workspace", "dev")

	var line map[string]any
	if err := json.Unmarshal(out.Bytes(), &line); err != nil {
		t.Fatalf("output %q is not one JSON object: %v", out.String(), err)
	}
	if line["msg"] != "kept" || line["workspace"] != "dev" || strings.Contains(out.String(), "dropped") {
		t.Fatalf("output = %s, want only the warn record", out.String())
	}
}

func TestParseLogRefusesAnUnknownFormatOrLevel(t *testing.T) {
	for _, c := range [][2]string{{"yaml", "info"}, {"text", "loud"}} {
		if _, err := telemetry.ParseLog(c[0], c[1]); err == nil {
			t.Errorf("ParseLog(%q, %q) succeeded, want an error", c[0], c[1])
		}
	}
}

func TestServerAnswersProbesFromItsChecksAndServesMetrics(t *testing.T) {
	reg := telemetry.NewRegistry()
	counter := prometheus.NewCounter(prometheus.CounterOpts{Name: "hatch_test_total", Help: "test"})
	reg.MustRegister(counter)
	counter.Inc()
	server := &telemetry.Server{
		Gatherer: reg,
		Live:     telemetry.Always,
		Ready:    func(context.Context) error { return errors.New("sshpiperd refused") },
		Log:      slog.New(slog.DiscardHandler),
	}
	srv := httptest.NewServer(server.Handler())
	defer srv.Close()

	for path, want := range map[string]int{"/healthz": 200, "/readyz": 503, "/metrics": 200} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s status %d, want %d: %s", path, resp.StatusCode, want, body)
		}
		if path == "/metrics" && !strings.Contains(string(body), "hatch_test_total 1") || path == "/metrics" && !strings.Contains(string(body), "go_goroutines") {
			t.Errorf("/metrics misses the registered counter or the Go collector:\n%s", body)
		}
	}
}
