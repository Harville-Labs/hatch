package activity_test

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Harville-Labs/hatch/internal/activity"
	"github.com/Harville-Labs/hatch/internal/idle"
)

func stat(pid int, state string, start uint64) *fstest.MapFile {
	return &fstest.MapFile{Data: fmt.Appendf(nil, "%d (proc) %s 1 1 1 0 -1 4194560 100 0 0 0 0 0 0 0 20 0 1 0 %d 1000 100\n", pid, state, start)}
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func idleSeconds(t *testing.T, tracker *activity.Tracker) int64 {
	t.Helper()
	rec := httptest.NewRecorder()
	tracker.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	var r idle.Report
	if err := json.NewDecoder(rec.Body).Decode(&r); err != nil {
		t.Fatal(err)
	}
	return r.IdleSeconds
}

func TestProcessesSkipsNonProcessEntries(t *testing.T) {
	proc := fstest.MapFS{
		"1/stat":    stat(1, "S", 10),
		"42/stat":   stat(42, "Z", 50),
		"self/stat": stat(42, "Z", 50),
		"uptime":    {Data: []byte("1.0 1.0\n")},
		"43":        {Mode: fs.ModeDir | 0o555},
	}
	got, err := activity.Processes(proc)
	if err != nil {
		t.Fatal(err)
	}
	want := []idle.Process{{PID: 1, Start: 10}, {PID: 42, Start: 50, Zombie: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Processes = %+v, want %+v", got, want)
	}
}

func TestTrackerIdleTimeResetsWhileAProcessRuns(t *testing.T) {
	c := &clock{time.Unix(1000, 0)}
	proc := fstest.MapFS{"1/stat": stat(1, "S", 10), "7/stat": stat(7, "S", 11)}
	tracker := activity.New(proc, []int{1, 7}, c.now)
	sample := func() {
		t.Helper()
		if err := tracker.Sample(); err != nil {
			t.Fatal(err)
		}
	}

	sample()
	c.t = c.t.Add(30 * time.Second)
	sample()
	if got := idleSeconds(t, tracker); got != 30 {
		t.Fatalf("with only the baseline running, idle = %ds, want 30s", got)
	}

	proc["40/stat"] = stat(40, "S", 500)
	c.t = c.t.Add(10 * time.Second)
	sample()
	if got := idleSeconds(t, tracker); got != 40 {
		t.Fatalf("a process seen once doesn't count yet, idle = %ds, want 40s", got)
	}
	c.t = c.t.Add(10 * time.Second)
	sample()
	if got := idleSeconds(t, tracker); got != 0 {
		t.Fatalf("a process seen twice is activity, idle = %ds, want 0s", got)
	}

	delete(proc, "40/stat")
	c.t = c.t.Add(10 * time.Second)
	sample()
	c.t = c.t.Add(25 * time.Second)
	sample()
	if got := idleSeconds(t, tracker); got != 35 {
		t.Fatalf("after the process ends, idle = %ds, want 35s", got)
	}
}

func TestTrackerAnswersOnlyGET(t *testing.T) {
	tracker := activity.New(fstest.MapFS{}, nil, time.Now)
	rec := httptest.NewRecorder()
	tracker.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status %d, want 405", rec.Code)
	}
}

func TestTrackerReportsEachRemoteControlHarnesssState(t *testing.T) {
	dir := fstest.MapFS{
		"remote-control-claude.state": {Data: []byte("connected\n")},
		"remote-control-other.state":  {Data: []byte("starting\n")},
	}
	tracker := activity.New(fstest.MapFS{}, nil, time.Now)
	tracker.RemoteControl = activity.RemoteControlStates(dir, []string{"claude", "codex"})
	rec := httptest.NewRecorder()
	tracker.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	var r idle.Report
	if err := json.NewDecoder(rec.Body).Decode(&r); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"claude": "connected"}; !reflect.DeepEqual(r.RemoteControl, want) {
		t.Fatalf("remoteControl = %v, want %v", r.RemoteControl, want)
	}
}
