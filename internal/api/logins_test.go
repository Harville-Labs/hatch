package api_test

import (
	"context"
	"encoding/json"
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

	"github.com/Harville-Labs/hatch/internal/api"
	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const (
	authorizeURL = "https://claude.ai/oauth/authorize?code=true&state=abc"
	goodCode     = "good-code#secret-state"
	badCode      = "bad-code#secret-state"
)

// fakeLoginAgent is a login pod's hatch-login: it accepts goodCode and
// answers any other code with a message that echoes it.
type fakeLoginAgent struct {
	mu     sync.Mutex
	state  login.State
	addrs  []netip.AddrPort
	tokens []string
}

func (f *fakeLoginAgent) Status(_ context.Context, addr netip.AddrPort, token string) (login.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.addrs, f.tokens = append(f.addrs, addr), append(f.tokens, token)
	return login.Status{State: f.state, URL: authorizeURL}, nil
}

func (f *fakeLoginAgent) Code(_ context.Context, addr netip.AddrPort, token, code string) (login.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.addrs, f.tokens = append(f.addrs, addr), append(f.tokens, token)
	if code != goodCode {
		return login.Status{State: login.Pending, URL: authorizeURL, Message: "Invalid code " + code}, nil
	}
	f.state = login.LoggedIn
	return login.Status{State: login.LoggedIn}, nil
}

func loginHarness(t *testing.T) (*webHarness, *fakeLoginAgent) {
	t.Helper()
	h := newWebHarness(t, webSecret)
	agent := &fakeLoginAgent{state: login.Pending}
	h.service.Config.Logins = control.Logins{Enabled: true, StorageClassName: "rwx", Size: resource.MustParse("64Mi")}
	h.service.LoginPods = sandbox.NewLoginPods(h.kube, namespace)
	h.service.LoginAgent = agent
	return h, agent
}

// runLoginPod stands in for the Job controller: it starts the Job's pod.
func runLoginPod(t *testing.T, h *webHarness, job *batchv1.Job, ip string) {
	t.Helper()
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:            job.Name + "-x",
			Labels:          map[string]string{batchv1.JobNameLabel: job.Name},
			OwnerReferences: []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Name: job.Name, UID: job.UID, Controller: new(true)}},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, PodIP: ip},
	}
	if _, err := h.kube.CoreV1().Pods(namespace).Create(context.Background(), pod, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func loginJob(t *testing.T, h *webHarness, user workspace.Name) *batchv1.Job {
	t.Helper()
	job, err := h.kube.BatchV1().Jobs(namespace).Get(context.Background(), control.LoginJobName(user, string(control.Claude)), metav1.GetOptions{})
	if err != nil {
		return nil
	}
	return job
}

func decodeLogin(t *testing.T, body string) control.LoginView {
	t.Helper()
	var v control.LoginView
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return v
}

func TestLoginsAre404WhenLoginsAreOff(t *testing.T) {
	h := newWebHarness(t, webSecret)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	for _, route := range [][2]string{{http.MethodGet, "/api/logins"}, {http.MethodPost, "/api/logins/claude"}, {http.MethodDelete, "/api/logins/claude"}} {
		if status, body, _ := ada.do(route[0], route[1], ""); status != http.StatusNotFound {
			t.Errorf("%s %s with logins off: %d %s, want 404", route[0], route[1], status, body)
		}
	}
}

func TestABrowserLogsInThroughALoginPodAndTheCodeIsNeverLoggedOrReturned(t *testing.T) {
	h, agent := loginHarness(t)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	var answers []string
	call := func(method, path, body string) (int, string) {
		status, answer, _ := ada.do(method, path, body)
		answers = append(answers, answer)
		return status, answer
	}

	if status, body := call(http.MethodGet, "/api/logins", ""); status != http.StatusOK || !strings.HasPrefix(body, `{"logins":[{"harness":"claude","state":"none"},`) {
		t.Fatalf("GET /api/logins before a login: %d %s", status, body)
	}
	status, body := call(http.MethodPost, "/api/logins/claude", "")
	if v := decodeLogin(t, body); status != http.StatusCreated || v.State != control.LoginPending || v.URL != "" {
		t.Fatalf("POST /api/logins/claude: %d %s, want 201 pending", status, body)
	}
	job := loginJob(t, h, "ada")
	if job == nil || job.Labels[workspace.OwnerLabel] != "ada" || control.LoginToken(job) == "" {
		t.Fatalf("login job = %+v, want ada's with a token", job)
	}
	if status, _ := call(http.MethodPost, "/api/logins/claude", ""); status != http.StatusCreated || control.LoginToken(loginJob(t, h, "ada")) != control.LoginToken(job) {
		t.Fatalf("a second POST while pending: %d, or it replaced the login job", status)
	}
	if status, body := call(http.MethodPost, "/api/logins/claude/code", `{"code":"`+goodCode+`"}`); status != http.StatusBadRequest || !strings.Contains(body, "no login is waiting") {
		t.Fatalf("a code before the pod runs: %d %s", status, body)
	}
	runLoginPod(t, h, job, "10.0.0.40")
	status, body = call(http.MethodGet, "/api/logins", "")
	if status != http.StatusOK || !strings.Contains(body, `"state":"pending","url":"`+strings.ReplaceAll(authorizeURL, "&", `\u0026`)+`"`) {
		t.Fatalf("GET /api/logins while the pod runs: %d %s, want pending with the URL", status, body)
	}

	status, body = call(http.MethodPost, "/api/logins/claude/code", `{"code":"`+badCode+`"}`)
	if status != http.StatusBadRequest || !strings.Contains(body, "Invalid code") {
		t.Fatalf("a refused code: %d %s, want 400 with the CLI's message", status, body)
	}
	status, body = call(http.MethodPost, "/api/logins/claude/code", `{"code":"`+goodCode+`"}`)
	if v := decodeLogin(t, body); status != http.StatusOK || v.State != control.LoginLoggedIn || v.UpdatedAt == nil {
		t.Fatalf("a good code: %d %s, want 200 loggedIn", status, body)
	}
	if loginJob(t, h, "ada") != nil {
		t.Error("the login job outlived the login")
	}
	if status, body := call(http.MethodGet, "/api/logins", ""); status != http.StatusOK || !strings.Contains(body, `"state":"loggedIn"`) {
		t.Fatalf("GET /api/logins after the login: %d %s, want loggedIn from the claim", status, body)
	}
	for _, addr := range agent.addrs {
		if addr != netip.MustParseAddrPort("10.0.0.40:8224") {
			t.Errorf("the API reached %s, not the login pod's 10.0.0.40:8224", addr)
		}
	}
	for _, token := range agent.tokens {
		if token != control.LoginToken(job) {
			t.Error("the API called the login pod without its token")
		}
	}
	for _, secret := range []string{goodCode, badCode, "secret-state"} {
		if strings.Contains(h.logs.String(), secret) {
			t.Errorf("the log holds a code: %s", h.logs.String())
		}
		for _, answer := range answers {
			if strings.Contains(answer, secret) {
				t.Errorf("an answer holds a code: %s", answer)
			}
		}
	}
}

func TestALoginActsOnlyOnTheCallersOwnLoginPod(t *testing.T) {
	h, agent := loginHarness(t)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	ada.do(http.MethodPost, "/api/logins/claude", "")
	runLoginPod(t, h, loginJob(t, h, "ada"), "10.0.0.41")

	token, err := h.issuer.Mint("bob-sub", audience, h.clock.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	bob := h.browser(t)
	auth := []string{"Authorization", "Bearer " + token}
	if status, body, _ := bob.do(http.MethodGet, "/api/logins", "", auth...); status != http.StatusOK || !strings.Contains(body, `"state":"none"`) {
		t.Fatalf("bob's GET /api/logins: %d %s, want his own, none", status, body)
	}
	if status, body, _ := bob.do(http.MethodPost, "/api/logins/claude/code", `{"code":"`+goodCode+`"}`, auth...); status != http.StatusBadRequest {
		t.Fatalf("bob's code: %d %s, want 400 for no pending login", status, body)
	}
	if len(agent.addrs) != 0 {
		t.Fatalf("bob's requests reached ada's login pod: %v", agent.addrs)
	}
	if status, body, _ := ada.do(http.MethodPost, "/api/logins/codex", ""); status != http.StatusNotFound {
		t.Fatalf("a harness hatch can't log in: %d %s, want 404", status, body)
	}
	if status, body, _ := ada.do(http.MethodPost, "/api/logins/claude/code", `{"code":"`+strings.Repeat("x", login.MaxCode)+`"}`); status != http.StatusBadRequest {
		t.Fatalf("a body over 4 KiB: %d %s, want 400", status, body)
	}
}

func TestLogoutEmptiesTheLoginWithALogoutPod(t *testing.T) {
	h, _ := loginHarness(t)
	ada := h.browser(t)
	ada.signIn("ada-sub")
	go func() {
		for range 50 {
			time.Sleep(100 * time.Millisecond)
			job := loginJob(t, h, "ada")
			if job == nil {
				continue
			}
			if job.Labels[workspace.LoginActionLabel] != string(control.LogOut) || !strings.Contains(strings.Join(job.Spec.Template.Spec.Containers[0].Command, " "), "--logout") {
				return
			}
			job.Status.Succeeded = 1
			job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
			_, _ = h.kube.BatchV1().Jobs(namespace).UpdateStatus(context.Background(), job, metav1.UpdateOptions{})
			return
		}
	}()
	status, body, _ := ada.do(http.MethodDelete, "/api/logins/claude", "")
	if v := decodeLogin(t, body); status != http.StatusOK || v.State != control.LoginNone {
		t.Fatalf("DELETE /api/logins/claude: %d %s, want 200 none", status, body)
	}
	claim, err := h.kube.CoreV1().PersistentVolumeClaims(namespace).Get(context.Background(), "hatch-login-ada", metav1.GetOptions{})
	if err != nil || claim.Annotations["hatch.harville.dev/login-claude"] != control.LoginNone {
		t.Fatalf("claim = %+v, %v; want the logout recorded", claim, err)
	}
	if loginJob(t, h, "ada") != nil {
		t.Error("the logout job outlived the logout")
	}
}

var _ api.LoginAgent = (*fakeLoginAgent)(nil)
