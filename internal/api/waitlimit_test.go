package api_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"github.com/Harville-Labs/hatch/internal/api"
)

// readsOf sends on the returned channel each time the Sandbox name is read.
// A wait reads its workspace once and then every few seconds.
func readsOf(h *webHarness, name string) <-chan struct{} {
	reads := make(chan struct{}, 64)
	h.sandbox.PrependReactor("get", "sandboxes", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if action.(k8stesting.GetAction).GetName() == name {
			select {
			case reads <- struct{}{}:
			default:
			}
		}
		return false, nil, nil
	})
	return reads
}

func cancelled() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func TestAWaitOverTheUsersLimitIsRefusedAtOnceAndACancelledWaitFreesItsSlot(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"slow"}`)
	arrived := readsOf(h, "slow")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, api.MaxWaitsPerUser)
	for range api.MaxWaitsPerUser {
		go func() {
			_, err := h.service.Wait(ctx, "ada", api.WaitInput{Name: "slow", Timeout: "1m"})
			done <- err
		}()
	}
	for i := range api.MaxWaitsPerUser {
		select {
		case <-arrived:
		case <-time.After(5 * time.Second):
			t.Fatalf("only %d of %d waits started", i, api.MaxWaitsPerUser)
		}
	}

	over, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	start := time.Now()
	if _, err := h.service.Wait(over, "ada", api.WaitInput{Name: "slow", Timeout: "1m"}); !errors.Is(err, api.ErrTooManyWaits) || time.Since(start) > time.Second {
		t.Fatalf("a wait over the limit answered %v after %s; want ErrTooManyWaits at once", err, time.Since(start))
	}
	if _, err := h.service.Wait(cancelled(), "bob", api.WaitInput{Name: "missing"}); errors.Is(err, api.ErrTooManyWaits) {
		t.Errorf("ada's waits held up bob's: %v", err)
	}

	cancel()
	for range api.MaxWaitsPerUser {
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("a cancelled wait answered %v; want context.Canceled", err)
		}
	}
	if _, err := h.service.Wait(cancelled(), "ada", api.WaitInput{Name: "slow", Timeout: "1m"}); !errors.Is(err, context.Canceled) {
		t.Errorf("after the client cancelled every wait, a new one answered %v; want it to start", err)
	}
}

func TestAWaitFreesItsSlotWhenItTimesOutIsReadyOrFails(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"slow"}`)
	ada.do(http.MethodPost, "/api/workspaces", `{"name":"rc","remoteControl":["codex"]}`)
	startPod(t, h.sandbox, h.kube, "rc", "10.0.0.9")
	serveRemoteControl(t, h, "rc", "connected")

	for _, c := range []struct {
		exit  string
		input api.WaitInput
		ok    func(api.Waited, error) bool
	}{
		{"timeout", api.WaitInput{Name: "slow", Timeout: "1s"}, func(w api.Waited, err error) bool { return err == nil && !w.Ready }},
		{"ready", api.WaitInput{Name: "rc", Timeout: "5s"}, func(w api.Waited, err error) bool { return err == nil && w.Ready }},
		{"missing workspace", api.WaitInput{Name: "missing"}, func(_ api.Waited, err error) bool { return err != nil && !errors.Is(err, api.ErrTooManyWaits) }},
	} {
		for i := range api.MaxWaitsPerUser + 1 {
			if got, err := h.service.Wait(context.Background(), "ada", c.input); !c.ok(got, err) {
				t.Fatalf("%s, wait %d: %+v, %v; want each wait to free its slot as it answers", c.exit, i+1, got, err)
			}
		}
	}
}
