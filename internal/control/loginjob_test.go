package control_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

func claudeLogin(t *testing.T, c control.Config) control.Login {
	t.Helper()
	l, err := c.ParseLogin("claude")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestParseLoginNeedsLoginsOnAndAHarnessHatchLogsIn(t *testing.T) {
	if _, err := newConfig(t).ParseLogin("claude"); !errors.Is(err, control.ErrLoginsOff) {
		t.Fatalf("ParseLogin with logins off = %v, want ErrLoginsOff", err)
	}
	for _, h := range []string{"codex", "../claude", ""} {
		if _, err := withLogins(newConfig(t)).ParseLogin(h); !errors.Is(err, control.ErrUnknownLogin) {
			t.Fatalf("ParseLogin(%q) = %v, want ErrUnknownLogin", h, err)
		}
	}
}

func TestALoginJobIsIsolatedLikeAWorkspaceAndBindsOnlyItsOwnersLogin(t *testing.T) {
	c := withLogins(newConfig(t))
	job, err := c.LoginJob("ada", claudeLogin(t, c), control.LogIn, "", "tok")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{workspace.Label: "true", workspace.OwnerLabel: "ada", workspace.LoginLabel: "claude", workspace.LoginActionLabel: "login"}
	if job.Name != "hatch-login-ada-claude" || !equality.Semantic.DeepEqual(job.Labels, want) || !equality.Semantic.DeepEqual(job.Spec.Template.Labels, want) {
		t.Fatalf("job %s labeled %v, pod labeled %v; want hatch-login-ada-claude labeled %v", job.Name, job.Labels, job.Spec.Template.Labels, want)
	}
	if *job.Spec.BackoffLimit != 0 || *job.Spec.ActiveDeadlineSeconds != 900 || job.Spec.TTLSecondsAfterFinished == nil {
		t.Fatalf("job spec = %+v, want one try, a 15 minute deadline and a TTL", job.Spec)
	}
	pod := job.Spec.Template.Spec
	tmpl := c.Template.Spec.PodTemplate.Spec
	ws := tmpl.Containers[slices.IndexFunc(tmpl.Containers, func(ct corev1.Container) bool { return ct.Name == control.Container })]
	if pod.RuntimeClassName == nil || *pod.RuntimeClassName != "kata" || *pod.AutomountServiceAccountToken || !equality.Semantic.DeepEqual(pod.SecurityContext, tmpl.SecurityContext) {
		t.Fatalf("pod runs under %v, automounts %v, security %+v; want the workspace's", pod.RuntimeClassName, *pod.AutomountServiceAccountToken, pod.SecurityContext)
	}
	if len(pod.Containers) != 1 || len(pod.InitContainers) != 1 || pod.InitContainers[0].Name != control.LoginContainer {
		t.Fatalf("containers %d, init containers %+v; want one of each", len(pod.Containers), pod.InitContainers)
	}
	ct := pod.Containers[0]
	if ct.Image != ws.Image || !equality.Semantic.DeepEqual(ct.SecurityContext, ws.SecurityContext) {
		t.Fatalf("login container runs %s with %+v, want the workspace's image and security context", ct.Image, ct.SecurityContext)
	}
	command := strings.Join(ct.Command, " ")
	if !strings.Contains(command, "hatch-login --listen :8224 --install curl -fsSL https://claude.ai/install.sh | bash -- claude auth login") {
		t.Fatalf("command = %q", command)
	}
	if control.LoginToken(job) != "tok" {
		t.Fatalf("token = %q", control.LoginToken(job))
	}
	bind := slices.IndexFunc(ct.VolumeMounts, func(m corev1.VolumeMount) bool { return m.Name == control.LoginVolume })
	if bind < 0 || ct.VolumeMounts[bind].MountPath != "/home/hatch/.claude/.credentials.json" || ct.VolumeMounts[bind].SubPath != "claude/.credentials.json" {
		t.Fatalf("mounts = %+v, want the shared file bound by subPath", ct.VolumeMounts)
	}
	for _, v := range pod.Volumes {
		switch {
		case v.Name == control.HomeVolume && v.EmptyDir != nil:
		case v.Name == control.LoginVolume && v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName == "hatch-login-ada":
		default:
			t.Fatalf("unexpected volume %+v", v)
		}
	}

	out, err := c.LoginJob("ada", claudeLogin(t, c), control.LogOut, "", "tok")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(out.Spec.Template.Spec.Containers[0].Command, " "); !strings.HasSuffix(got, "hatch-login --logout /home/hatch/.claude/.credentials.json") {
		t.Fatalf("logout command = %q", got)
	}
}

func TestALoginJobNamesEachContainerOnceSoKubernetesAcceptsIt(t *testing.T) {
	c := withLogins(newConfig(t))
	for _, action := range []control.LoginAction{control.LogIn, control.LogOut} {
		job, err := c.LoginJob("ada", claudeLogin(t, c), action, "", "tok")
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, ct := range slices.Concat(job.Spec.Template.Spec.InitContainers, job.Spec.Template.Spec.Containers) {
			if seen[ct.Name] {
				t.Fatalf("%s job names two containers %q; Kubernetes refuses the Job", action, ct.Name)
			}
			seen[ct.Name] = true
		}
	}
}

func TestALoginJobNeedsANameKubernetesAccepts(t *testing.T) {
	c := withLogins(newConfig(t))
	if _, err := c.LoginJob(workspace.Name(strings.Repeat("a", 60)), claudeLogin(t, c), control.LogIn, "", "tok"); err == nil {
		t.Fatal("LoginJob accepted a name over 63 characters")
	}
}

func TestViewLogin(t *testing.T) {
	started := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	claude := claudeLogin(t, withLogins(newConfig(t)))
	claim := func(state string, at time.Time) *corev1.PersistentVolumeClaim {
		return &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Annotations: control.LoginRecord(claude, control.LoginOutcome{State: state}, at)}}
	}
	job := func(action control.LoginAction, finished bool) *batchv1.Job {
		j := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{CreationTimestamp: metav1.NewTime(started), Labels: map[string]string{workspace.LoginActionLabel: string(action)}}}
		if finished {
			j.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue}}
		}
		return j
	}
	pending := &login.Status{State: login.Pending, URL: "https://claude.ai/oauth/authorize?x"}
	tests := []struct {
		name  string
		claim *corev1.PersistentVolumeClaim
		job   *batchv1.Job
		live  *login.Status
		want  string
		url   bool
	}{
		{"no claim yet", nil, nil, nil, control.LoginNone, false},
		{"a recorded login", claim(control.LoginLoggedIn, started), nil, nil, control.LoginLoggedIn, false},
		{"a record that isn't a state", claim("owned", started), nil, nil, control.LoginNone, false},
		{"a login pod still starting", claim(control.LoginLoggedIn, started.Add(-time.Hour)), job(control.LogIn, false), nil, control.LoginPending, false},
		{"a login pod showing its URL", nil, job(control.LogIn, false), pending, control.LoginPending, true},
		{"a login pod that logged in", nil, job(control.LogIn, false), &login.Status{State: login.LoggedIn, URL: "https://x"}, control.LoginLoggedIn, false},
		{"a login Job that ended unrecorded", claim(control.LoginLoggedIn, started.Add(-time.Hour)), job(control.LogIn, true), nil, control.LoginFailed, false},
		{"a login Job that ended after its outcome was recorded", claim(control.LoginLoggedIn, started.Add(time.Minute)), job(control.LogIn, true), nil, control.LoginLoggedIn, false},
		{"a logout Job", claim(control.LoginLoggedIn, started), job(control.LogOut, false), nil, control.LoginLoggedIn, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := control.ViewLogin(claude, tt.claim, tt.job, tt.live)
			if got.Harness != "claude" || got.State != tt.want || (got.URL != "") != tt.url {
				t.Fatalf("ViewLogin = %+v, want state %s with URL %v", got, tt.want, tt.url)
			}
		})
	}
}
