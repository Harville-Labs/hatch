package control_test

import (
	"encoding/json"
	"testing"
)

func TestFormOptionsOfferEverySizeInOrderWithTheDefaultsAndRemoteControlHarnesses(t *testing.T) {
	got, err := json.Marshal(newConfig(t).FormOptions())
	if err != nil {
		t.Fatal(err)
	}
	want := `{"images":["ghcr.io/harville-labs/hatch/workspace","docker.io/library/debian:13"],` +
		`"sizes":[{"name":"large","cpu":"4","memory":"8Gi","requests":{"cpu":"4","memory":"8Gi"},"gpu":0},` +
		`{"name":"medium","cpu":"2","memory":"4Gi","requests":{"cpu":"250m","memory":"512Mi"},"gpu":0},` +
		`{"name":"small","cpu":"1","memory":"2Gi","requests":{"cpu":"500m","memory":"2Gi"},"gpu":0}],` +
		`"defaultSize":"small","disk":"10Gi","remoteControl":["claude","codex","t3","opencode","antigravity","scuttle"],` +
		`"remoteControlHarnesses":[{"name":"claude","shareable":true},{"name":"codex","shareable":false},` +
		`{"name":"t3","shareable":false},{"name":"opencode","shareable":false},{"name":"antigravity","shareable":false},{"name":"scuttle","shareable":false}]}`
	if string(got) != want {
		t.Errorf("FormOptions =\n%s\nwant\n%s", got, want)
	}
}
