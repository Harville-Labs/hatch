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
	return statCPU(pid, 1, state, start, 0)
}

func statCPU(pid, ppid int, state string, start, cpu uint64) *fstest.MapFile {
	return &fstest.MapFile{Data: fmt.Appendf(nil, "%d (proc) %s %d 1 1 0 -1 4194560 100 0 0 0 %d 0 0 0 20 0 1 0 %d 1000 100\n", pid, state, ppid, cpu, start)}
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func idleSeconds(t *testing.T, tracker *activity.Tracker) int64 {
	t.Helper()
	return report(t, tracker).IdleSeconds
}

func report(t *testing.T, tracker *activity.Tracker) idle.Report {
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
	return r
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
	want := []idle.Process{{PID: 1, PPID: 1, Session: 1, Start: 10}, {PID: 42, PPID: 1, Session: 1, Start: 50, Zombie: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Processes = %+v, want %+v", got, want)
	}
}

func TestTrackerIdleTimeResetsWhileAProcessRuns(t *testing.T) {
	c := &clock{time.Unix(1000, 0)}
	proc := fstest.MapFS{"1/stat": stat(1, "S", 10), "7/stat": stat(7, "S", 11)}
	tracker := activity.New(proc, fstest.MapFS{}, idle.Baseline{Init: 1, Reporter: 7, Listener: 8}, nil, 10*time.Second, c.now)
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
	if got := report(t, tracker); got.IdleSeconds != 0 || !reflect.DeepEqual(got.InUse, []idle.Use{idle.UseProcess}) {
		t.Fatalf("a process seen twice is activity, got %+v, want idle 0s in use by a process", got)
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
	tracker := activity.New(fstest.MapFS{}, fstest.MapFS{}, idle.Baseline{}, nil, 10*time.Second, time.Now)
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
	tracker := activity.New(fstest.MapFS{}, fstest.MapFS{}, idle.Baseline{}, nil, 10*time.Second, time.Now)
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

func TestTrackerCountsADrivenRemoteControlHarnessButNotAConnectedOne(t *testing.T) {
	c := &clock{time.Unix(1000, 0)}
	proc := fstest.MapFS{
		"1/stat":  stat(1, "S", 1),
		"2/stat":  statCPU(2, 1, "S", 2, 0),
		"7/stat":  statCPU(7, 2, "S", 3, 0),
		"11/stat": statCPU(11, 7, "S", 4, 500),
		"23/stat": statCPU(23, 1, "S", 5, 790),
		"24/stat": statCPU(24, 23, "S", 5, 2587),
	}
	state := fstest.MapFS{"remote-control-claude.pids": {Data: []byte("11 24\n")}}
	tracker := activity.New(proc, state, idle.Baseline{Init: 1, Reporter: 2, Listener: 7}, []string{"claude"}, 10*time.Second, c.now)
	step := func(cpu uint64) idle.Report {
		t.Helper()
		proc["24/stat"] = statCPU(24, 23, "S", 5, cpu)
		c.t = c.t.Add(10 * time.Second)
		if err := tracker.Sample(); err != nil {
			t.Fatal(err)
		}
		return report(t, tracker)
	}

	step(2587)
	if got := step(2589); got.IdleSeconds != 20 || got.InUse != nil {
		t.Fatalf("a connected harness running 20ms in 10s: %+v, want idle 20s and no use", got)
	}
	if got := step(2700); got.IdleSeconds != 0 || !reflect.DeepEqual(got.InUse, []idle.Use{idle.UseRemoteControl}) {
		t.Fatalf("a harness running over a second in 10s: %+v, want in use by Remote Control", got)
	}
}

func TestTrackerKnowsWhichHarnessWorksBeforeItsNextSample(t *testing.T) {
	proc := fstest.MapFS{
		"1/stat":  stat(1, "S", 1),
		"2/stat":  statCPU(2, 1, "S", 2, 0),
		"23/stat": statCPU(23, 1, "S", 5, 0),
		"24/stat": statCPU(24, 23, "S", 5, 1000),
		"34/stat": statCPU(34, 23, "S", 6, 1000),
	}
	state := fstest.MapFS{
		"remote-control-claude.pids": {Data: []byte("11 24\n")},
		"remote-control-codex.pids":  {Data: []byte("12 34\n")},
	}
	tracker := activity.New(proc, state, idle.Baseline{Init: 1, Reporter: 2, Listener: 7}, []string{"claude", "codex"}, 10*time.Second, time.Now)
	step := func(what string, claude, codex bool) {
		t.Helper()
		if got := [2]bool{tracker.Busy("claude"), tracker.Busy("codex")}; got != [2]bool{claude, codex} {
			t.Errorf("%s: claude and codex busy = %v, want %v", what, got, [2]bool{claude, codex})
		}
	}
	sample := func() {
		t.Helper()
		if err := tracker.Sample(); err != nil {
			t.Fatal(err)
		}
	}
	sample()
	step("nobody drives either", false, false)
	proc["24/stat"] = statCPU(24, 23, "S", 5, 1050)
	step("claude started to work since the sample", true, false)
	sample()
	step("claude worked in the latest sample", true, false)
	sample()
	step("claude has been quiet for a whole sample", false, false)
	proc["24/stat"] = &fstest.MapFile{Data: []byte("not a stat line")}
	step("hatch can't tell", true, true)
}

func TestTrackerCountsARunningTask(t *testing.T) {
	c := &clock{time.Unix(1000, 0)}
	state := fstest.MapFS{
		"tasks/a/state": {Data: []byte("succeeded\n")},
		"tasks/b/state": {Data: []byte("running\n")},
	}
	tracker := activity.New(fstest.MapFS{"1/stat": stat(1, "S", 1)}, state, idle.Baseline{Init: 1}, nil, 10*time.Second, c.now)
	c.t = c.t.Add(time.Minute)
	if err := tracker.Sample(); err != nil {
		t.Fatal(err)
	}
	if got := report(t, tracker); got.IdleSeconds != 0 || !reflect.DeepEqual(got.InUse, []idle.Use{idle.UseTask}) {
		t.Fatalf("a running task: %+v, want idle 0s in use by a task", got)
	}
	state["tasks/b/state"] = &fstest.MapFile{Data: []byte("failed\n")}
	c.t = c.t.Add(time.Minute)
	if err := tracker.Sample(); err != nil {
		t.Fatal(err)
	}
	if got := report(t, tracker); got.IdleSeconds != 60 || got.InUse != nil {
		t.Fatalf("after the task ends: %+v, want idle 60s and no use", got)
	}
}

func TestRemoteControlProcessesReadsEachSupervisorsPIDs(t *testing.T) {
	dir := fstest.MapFS{
		"remote-control-claude.pids":      {Data: []byte("11 24\n")},
		"remote-control-codex.pids":       {Data: []byte("12\n")},
		"remote-control-t3.pids":          {Data: []byte("13 x\n")},
		"remote-control-opencode.pids":    {Data: []byte("1 2 3\n")},
		"remote-control-antigravity.pids": {Data: []byte("-4\n")},
		"moved-claude-0b7c1c52.pids":      {Data: []byte("31 32\n")},
	}
	got := activity.RemoteControlProcesses(dir, []string{"claude", "codex", "t3", "opencode", "antigravity", "missing"})
	want := []idle.RemoteControlProcesses{{Supervisor: 31, Harness: 32}, {Name: "claude", Supervisor: 11, Harness: 24}, {Name: "codex", Supervisor: 12}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("RemoteControlProcesses = %+v, want %+v", got, want)
	}
}

func TestTrackerReportsTheSetupState(t *testing.T) {
	report := func(dir fstest.MapFS) idle.Report {
		tracker := activity.New(fstest.MapFS{}, fstest.MapFS{}, idle.Baseline{}, nil, 10*time.Second, time.Now)
		tracker.Setup = activity.SetupState(dir)
		rec := httptest.NewRecorder()
		tracker.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		var r idle.Report
		if err := json.NewDecoder(rec.Body).Decode(&r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	if got := report(fstest.MapFS{"setup.state": {Data: []byte("clone-failed\n")}}).Setup; got != "clone-failed" {
		t.Errorf("setup = %q, want clone-failed", got)
	}
	if got := report(fstest.MapFS{}).Setup; got != "" {
		t.Errorf("setup before hatch-setup wrote a state = %q, want empty", got)
	}
}
