package telemetry_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/gateway"
	"github.com/Harville-Labs/hatch/internal/idler"
)

var (
	hatchMetric = regexp.MustCompile(`\bhatch_[a-z_]+\b`)
	descName    = regexp.MustCompile(`fqName: "([a-z_]+)"`)
)

// recorder is a Registerer that keeps the name of every metric registered.
type recorder map[string]bool

func (r recorder) Register(c prometheus.Collector) error {
	descs := make(chan *prometheus.Desc)
	go func() {
		c.Describe(descs)
		close(descs)
	}()
	for d := range descs {
		r[descName.FindStringSubmatch(d.String())[1]] = true
	}
	return nil
}

func (r recorder) MustRegister(cs ...prometheus.Collector) {
	for _, c := range cs {
		_ = r.Register(c)
	}
}

func (r recorder) Unregister(prometheus.Collector) bool { return false }

// exported lists every metric name the gateway, API and idler register.
func exported() recorder {
	names := recorder{}
	gateway.NewMetrics(names)
	api.NewMetrics(names)
	idler.NewMetrics(names)
	names.MustRegister(api.Inventory{})
	return names
}

func TestTheChartsDashboardAndAlertsUseOnlyMetricsHatchExports(t *testing.T) {
	names := exported()
	for _, file := range []string{"../../charts/hatch/files/dashboard.json", "../../charts/hatch/files/prometheus-rules.yaml"} {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, used := range hatchMetric.FindAllString(string(text), -1) {
			base := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(used, "_bucket"), "_count"), "_sum")
			if !names[used] && !names[base] {
				t.Errorf("%s uses %s, which no hatch component exports", file, used)
			}
		}
	}
}
