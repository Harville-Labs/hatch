package gateway_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Harville-Labs/hatch/internal/gateway"
)

func gatewayImageEnv(t *testing.T) map[string]string {
	t.Helper()
	dockerfile, err := os.ReadFile("../../images/gateway/Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	inEnv := false
	for _, line := range strings.Split(string(dockerfile), "\n") {
		fields := strings.Fields(strings.TrimSuffix(strings.TrimSpace(line), "\\"))
		if len(fields) > 0 && fields[0] == "ENV" {
			inEnv, fields = true, fields[1:]
		}
		if !inEnv {
			continue
		}
		for _, f := range fields {
			if k, v, ok := strings.Cut(f, "="); ok {
				env[k] = v
			}
		}
		inEnv = strings.HasSuffix(strings.TrimSpace(line), "\\")
	}
	return env
}

func TestTheGatewayImageOutlastsAWakeAndKeepsItsAdminAPIOnLoopback(t *testing.T) {
	env := gatewayImageEnv(t)
	grace, err := time.ParseDuration(env["SSHPIPERD_LOGIN_GRACE_TIME"])
	if err != nil {
		t.Fatalf("SSHPIPERD_LOGIN_GRACE_TIME = %q: %v", env["SSHPIPERD_LOGIN_GRACE_TIME"], err)
	}
	if grace <= gateway.DefaultWakeTimeout {
		t.Errorf("SSHPIPERD_LOGIN_GRACE_TIME = %s, want more than gateway.DefaultWakeTimeout (%s), or sshpiperd drops logins still waking", grace, gateway.DefaultWakeTimeout)
	}
	if got := env["SSHPIPERD_DROP_HOSTKEYS_MESSAGE"]; got != "true" {
		t.Errorf("SSHPIPERD_DROP_HOSTKEYS_MESSAGE = %q, want true, or OpenSSH's UpdateHostKeys warns on every login", got)
	}
	if got := env["SSHPIPERD_ADMIN_GRPC_ADDRESS"]; got != "127.0.0.1" {
		t.Errorf("SSHPIPERD_ADMIN_GRPC_ADDRESS = %q, want 127.0.0.1: the admin API ends sessions and has no auth", got)
	}
}
