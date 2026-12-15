package api_test

import (
	"context"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	deviceCode = "4F2A-9C1B"
	patToken   = "glpat-e2e-secret-token"
)

// fakeForgeLogin is a forge's login pod: it answers status, and takes a token
// as its code.
type fakeForgeLogin struct {
	mu     sync.Mutex
	status login.Status
	codes  []string
}

func (f *fakeForgeLogin) Status(context.Context, netip.AddrPort, string) (login.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status, nil
}

func (f *fakeForgeLogin) Code(_ context.Context, _ netip.AddrPort, _, code string) (login.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.codes = append(f.codes, code)
	if code != patToken {
		return login.Status{State: login.Failed, Message: "GitLab at gitlab.com refused the token " + code}, nil
	}
	f.status = login.Status{State: login.LoggedIn, Account: "ada.l"}
	return f.status, nil
}

func (f *fakeForgeLogin) set(st login.Status) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = st
}

func forgeHarness(t *testing.T) (*webHarness, *fakeForgeLogin) {
	t.Helper()
	h := newWebHarness(t, webSecret)
	agent := &fakeForgeLogin{status: login.Status{State: login.Pending}}
	h.service.Config.Logins = control.Logins{Enabled: true, StorageClassName: "rwx", Size: resource.MustParse("64Mi")}
	h.service.LoginPods = sandbox.NewLoginPods(h.kube, namespace)
	h.service.LoginAgent = agent
	return h, agent
}

func forgeJob(t *testing.T, h *webHarness, forge string) *batchv1.Job {
	t.Helper()
	job, err := h.kube.BatchV1().Jobs(namespace).Get(context.Background(), control.LoginJobName("ada", forge), metav1.GetOptions{})
	if err != nil {
		return nil
	}
	return job
}

func loginClaim(t *testing.T, h *webHarness) map[string]string {
	t.Helper()
	claim, err := h.kube.CoreV1().PersistentVolumeClaims(namespace).Get(context.Background(), "hatch-login-ada", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return claim.Annotations
}

// finishJobs stands in for the Job controller finishing each logout Job.
func finishJobs(t *testing.T, h *webHarness, forge string) {
	t.Helper()
	go func() {
		for range 50 {
			time.Sleep(100 * time.Millisecond)
			job := forgeJob(t, h, forge)
			if job == nil || job.Labels[workspace.LoginActionLabel] != string(control.LogOut) {
				continue
			}
			job.Status.Succeeded = 1
			job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
			_, _ = h.kube.BatchV1().Jobs(namespace).UpdateStatus(context.Background(), job, metav1.UpdateOptions{})
			return
		}
	}()
}

func TestAGitHubLinkShowsTheDeviceCodeOnlyToTheOwnerAndRecordsTheAccountAndHost(t *testing.T) {
	h, agent := forgeHarness(t)
	ada := h.browser(t)
	ada.signIn("ada-sub")

	if status, body, _ := ada.do(http.MethodPost, "/api/logins/github", `{"host":"https://evil.example/x"}`); status != http.StatusBadRequest || !strings.Contains(body, "hostname") {
		t.Fatalf("a host with a scheme: %d %s, want 400", status, body)
	}
	status, body, _ := ada.do(http.MethodPost, "/api/logins/github", `{"host":"GHES.example.com"}`)
	if v := decodeLogin(t, body); status != http.StatusCreated || v.State != control.LoginPending || v.Host != "ghes.example.com" {
		t.Fatalf("POST /api/logins/github: %d %s, want 201 pending at ghes.example.com", status, body)
	}
	job := forgeJob(t, h, "github")
	if job == nil || control.LoginHost(job) != "ghes.example.com" || !strings.Contains(strings.Join(job.Spec.Template.Spec.Containers[0].Command, " "), "hatch-forge login github ghes.example.com") {
		t.Fatalf("login job = %+v, want hatch-forge linking ghes.example.com", job)
	}
	runLoginPod(t, h, job, "10.0.0.50")
	agent.set(login.Status{State: login.Pending, URL: "https://ghes.example.com/login/device", UserCode: deviceCode})
	_, body, _ = ada.do(http.MethodGet, "/api/logins", "")
	if !strings.Contains(body, `"userCode":"`+deviceCode+`"`) || !strings.Contains(body, `"url":"https://ghes.example.com/login/device"`) {
		t.Fatalf("GET /api/logins while gh waits: %s, want the device code and URL", body)
	}

	agent.set(login.Status{State: login.LoggedIn, Account: "octo"})
	_, body, _ = ada.do(http.MethodGet, "/api/logins", "")
	if strings.Contains(body, deviceCode) || !strings.Contains(body, `"harness":"github","state":"loggedIn","host":"ghes.example.com","account":"octo"`) {
		t.Fatalf("GET /api/logins after the owner approved: %s, want linked as octo, no code", body)
	}
	if forgeJob(t, h, "github") != nil {
		t.Error("the login job outlived the link")
	}
	if got := loginClaim(t, h); got["hatch.harville.dev/login-github-account"] != "octo" || got["hatch.harville.dev/login-github-host"] != "ghes.example.com" {
		t.Fatalf("claim annotations = %v, want the account and host recorded", got)
	}
	if strings.Contains(h.logs.String(), deviceCode) {
		t.Errorf("the log holds the device code: %s", h.logs.String())
	}

	if status, body, _ := ada.do(http.MethodPost, "/api/logins/github", `{"host":"github.com"}`); status != http.StatusBadRequest || !strings.Contains(body, "sign out first") {
		t.Fatalf("linking another host while linked: %d %s, want 400 sign out first", status, body)
	}
	status, body, _ = ada.do(http.MethodPost, "/api/logins/github", "")
	if v := decodeLogin(t, body); status != http.StatusCreated || v.State != control.LoginPending || v.Host != "ghes.example.com" {
		t.Fatalf("re-linking with no host: %d %s, want 201 pending at the linked ghes.example.com", status, body)
	}

	finishJobs(t, h, "github")
	status, body, _ = ada.do(http.MethodDelete, "/api/logins/github", "")
	if v := decodeLogin(t, body); status != http.StatusOK || v.State != control.LoginNone || v.Account != "" || v.Host != "github.com" {
		t.Fatalf("DELETE /api/logins/github: %d %s, want none, no account, back to the default host", status, body)
	}
	if got := loginClaim(t, h); got["hatch.harville.dev/login-github-account"] != "" || got["hatch.harville.dev/login-github-host"] != "" {
		t.Fatalf("claim annotations = %v, want the account and host cleared", got)
	}
}

func TestALogoutPodSignsTheForgeOutOfTheHostItIsLinkedAt(t *testing.T) {
	h, _ := forgeHarness(t)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/logins/gitlab", `{"host":"gitlab.example.com"}`)
	if _, err := h.kube.CoreV1().PersistentVolumeClaims(namespace).Patch(context.Background(), "hatch-login-ada", "application/merge-patch+json",
		[]byte(`{"metadata":{"annotations":{"hatch.harville.dev/login-gitlab":"loggedIn","hatch.harville.dev/login-gitlab-host":"gitlab.example.com","hatch.harville.dev/login-gitlab-account":"ada"}}}`), metav1.PatchOptions{}); err != nil {
		t.Fatal(err)
	}
	var command string
	go func() {
		for range 50 {
			time.Sleep(100 * time.Millisecond)
			if job := forgeJob(t, h, "gitlab"); job != nil && job.Labels[workspace.LoginActionLabel] == string(control.LogOut) {
				command = strings.Join(job.Spec.Template.Spec.Containers[0].Command, " ")
				return
			}
		}
	}()
	finishJobs(t, h, "gitlab")
	if status, body, _ := ada.do(http.MethodDelete, "/api/logins/gitlab", ""); status != http.StatusOK {
		t.Fatalf("DELETE /api/logins/gitlab: %d %s", status, body)
	}
	if command != "/usr/bin/tini -- hatch-forge logout gitlab gitlab.example.com" {
		t.Fatalf("logout command = %q, want hatch-forge signing out of the linked host", command)
	}
}

func TestAGitLabTokenLinksThroughTheLoginPodAndIsNeverLoggedOrReturned(t *testing.T) {
	h, agent := forgeHarness(t)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/logins/gitlab", "")
	job := forgeJob(t, h, "gitlab")
	if job == nil || control.LoginHost(job) != "gitlab.com" {
		t.Fatalf("login job = %+v, want one for the default host gitlab.com", job)
	}
	runLoginPod(t, h, job, "10.0.0.51")
	agent.set(login.Status{State: login.Pending, URL: "https://gitlab.com/-/user_settings/personal_access_tokens?name=hatch&scopes=api,write_repository"})

	var answers []string
	status, body, _ := ada.do(http.MethodPost, "/api/logins/gitlab/code", `{"code":"glpat-wrong-secret"}`)
	answers = append(answers, body)
	if status != http.StatusBadRequest || !strings.Contains(body, "refused the token") {
		t.Fatalf("a refused token: %d %s, want 400 with glab's message", status, body)
	}
	if err := h.kube.CoreV1().Pods(namespace).Delete(context.Background(), job.Name+"-x", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	ada.do(http.MethodPost, "/api/logins/gitlab", "")
	runLoginPod(t, h, forgeJob(t, h, "gitlab"), "10.0.0.52")
	agent.set(login.Status{State: login.Pending, URL: "https://gitlab.com/-/user_settings/personal_access_tokens"})
	status, body, _ = ada.do(http.MethodPost, "/api/logins/gitlab/code", `{"code":"`+patToken+`"}`)
	answers = append(answers, body)
	if v := decodeLogin(t, body); status != http.StatusOK || v.State != control.LoginLoggedIn || v.Account != "ada.l" || v.Host != "gitlab.com" {
		t.Fatalf("a good token: %d %s, want linked as ada.l on gitlab.com", status, body)
	}
	for _, secret := range []string{patToken, "glpat-wrong-secret"} {
		if strings.Contains(h.logs.String(), secret) {
			t.Errorf("the log holds a token: %s", h.logs.String())
		}
		for _, answer := range answers {
			if strings.Contains(answer, secret) {
				t.Errorf("an answer holds a token: %s", answer)
			}
		}
	}
}

func TestAnAgentLearnsOnlyWhetherEachForgeIsLinkedAndNeverStartsASignIn(t *testing.T) {
	h := newHarness(t)
	h.service.Config.Logins = control.Logins{Enabled: true, StorageClassName: "rwx", Size: resource.MustParse("64Mi")}
	h.service.LoginPods = sandbox.NewLoginPods(h.kube, namespace)
	claim := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: "hatch-login-ada", Annotations: map[string]string{
		"hatch.harville.dev/login-github": "loggedIn", "hatch.harville.dev/login-github-account": "octo", "hatch.harville.dev/login-github-host": "github.com",
	}}}
	if _, err := h.kube.CoreV1().PersistentVolumeClaims(namespace).Create(context.Background(), claim, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	pending := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: control.LoginJobName("ada", "gitlab"), Labels: map[string]string{
		workspace.OwnerLabel: "ada", workspace.LoginLabel: "gitlab", workspace.LoginActionLabel: string(control.LogIn),
	}}}
	if _, err := h.kube.BatchV1().Jobs(namespace).Create(context.Background(), pending, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}

	out := mustCall(t, h.connect(t, "ada"), "git_logins", nil)
	forges, _ := out["forges"].([]any)
	if len(forges) != 2 {
		t.Fatalf("git_logins = %v, want github and gitlab", out)
	}
	want := []map[string]any{{"forge": "github", "linked": true, "account": "octo", "host": "github.com"}, {"forge": "gitlab", "linked": false}}
	for i, f := range forges {
		got, _ := f.(map[string]any)
		if len(got) != len(want[i]) {
			t.Fatalf("forge %d = %v, want only %v", i, got, want[i])
		}
		for k, v := range want[i] {
			if got[k] != v {
				t.Fatalf("forge %d = %v, want %v", i, got, want[i])
			}
		}
	}
	if howTo, _ := out["howTo"].(string); !strings.Contains(howTo, "Account page") {
		t.Fatalf("howTo = %q, want it to send the agent to the owner's Account page", howTo)
	}
	jobs, err := h.kube.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	if err != nil || len(jobs.Items) != 1 {
		t.Fatalf("jobs after git_logins = %v, %v; want only the pending one, untouched", jobs, err)
	}
}
