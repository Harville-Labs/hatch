package sandbox_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/Harville-Labs/hatch/internal/sandbox"
)

type unfiredDeadline struct{ context.Context }

func (unfiredDeadline) Deadline() (time.Time, bool) { return time.Now().Add(-time.Millisecond), true }

func TestAwaitingABuildOutlivesTheInstantItsDeadlinePasses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"apiVersion":"batch/v1","kind":"Job","metadata":{"name":"b"}}`)
	}))
	defer srv.Close()
	client, err := kubernetes.NewForConfig(&rest.Config{Host: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	builds := sandbox.NewBuilds(client, "hatch")
	if err := builds.Await(unfiredDeadline{t.Context()}, "b", func(*batchv1.Job) bool { return true }); err != nil {
		t.Errorf("Await = %v; want the build it read", err)
	}
}
