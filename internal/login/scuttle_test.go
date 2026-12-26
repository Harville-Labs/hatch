package login_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Harville-Labs/hatch/internal/login"
)

const fakeScuttle = `#!/bin/sh
[ "$*" = "pair --force --no-service" ] || exit 2
printf '\n  Pairing code\n\n      3WBK-DAH3\n\n'
echo "  Approve it at https://api.usescuttle.com/pair?code=3WBK-DAH3"
printf '  Or enter it in Scuttle → Settings → Connect & Account\n\n'
echo "  Waiting for approval (the code expires in about 10 min). Ctrl-C to cancel."
while [ ! -e "$HOME/approve" ]; do sleep 0.05; done
mkdir -p "$HOME/.scuttle" && echo '{"machineToken":"scm_x"}' >"$HOME/.scuttle/cloud.json"
`

func TestAScuttlePairingShowsItsCodeAndSignOutUnpairsTheMachine(t *testing.T) {
	w, home, r := workspaceWith(t, "scuttle")
	if err := os.WriteFile(filepath.Join(home, "bin", "scuttle"), []byte(fakeScuttle), 0o755); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(w.Handler(workspaceToken))
	defer srv.Close()
	if status, _, raw := signInCall(t, srv, http.MethodPost, "/scuttle/login", workspaceToken); status/100 != 2 {
		t.Fatalf("starting the pairing = %d %s", status, raw)
	}
	until(t, "the code shows", func() bool { return harnessStatus(w, "scuttle").Login.UserCode == "3WBK-DAH3" })
	if got := harnessStatus(w, "scuttle"); got.SignedIn != login.No || got.Login.URL != "https://api.usescuttle.com/pair?code=3WBK-DAH3" {
		t.Errorf("while it waits = %+v %+v", got, got.Login)
	}
	if err := os.WriteFile(filepath.Join(home, "approve"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	until(t, "the machine is paired", func() bool { return harnessStatus(w, "scuttle").SignedIn == login.Yes })
	scuttle, _ := login.HarnessNamed("scuttle")
	if err := w.Logout(t.Context(), scuttle); err != nil {
		t.Error(err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.ContainsFunc(r.args, func(a []string) bool { return slices.Equal(a, []string{"scuttle", "unpair", "--force"}) }) {
		t.Errorf("sign-out ran %q, want scuttle unpair --force", r.args)
	}
}
