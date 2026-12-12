// Package flags holds the command-line flags every hatch binary shares.
package flags

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/urfave/cli/v2"

	"github.com/Harville-Labs/hatch/internal/telemetry"
)

// Telemetry is the log format, log level and metrics address flags.
func Telemetry() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{Name: "log-format", Usage: "text or json", EnvVars: []string{"HATCH_LOG_FORMAT"}, Value: "text"},
		&cli.StringFlag{Name: "log-level", Usage: "debug, info, warn or error", EnvVars: []string{"HATCH_LOG_LEVEL"}, Value: "info"},
		&cli.StringFlag{Name: "metrics-listen", Usage: "address /metrics, /healthz and /readyz are served on", EnvVars: []string{"HATCH_METRICS_LISTEN"}, Value: ":9090"},
	}
}

// Log is the log format and level the flags set.
func Log(c *cli.Context) (telemetry.Log, error) {
	log, err := telemetry.ParseLog(c.String("log-format"), c.String("log-level"))
	if err != nil {
		return telemetry.Log{}, fmt.Errorf("HATCH_LOG_FORMAT and HATCH_LOG_LEVEL: %w", err)
	}
	return log, nil
}

// Logger writes to stderr in the format and at the level the flags set.
func Logger(c *cli.Context) (*slog.Logger, error) {
	log, err := Log(c)
	if err != nil {
		return nil, err
	}
	return log.Logger(os.Stderr), nil
}
