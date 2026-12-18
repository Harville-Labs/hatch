package control

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

type LoginAction string

const (
	LogIn  LoginAction = "login"
	LogOut LoginAction = "logout"

	LoginNone     = "none"
	LoginPending  = "pending"
	LoginLoggedIn = "loggedIn"
	LoginFailed   = "failed"

	LoginTokenEnv       = "HATCH_LOGIN_TOKEN"
	LoginHostAnnotation = "hatch.harville.dev/login-host"
	loginJobPrefix      = "hatch-login-"
	loginDeadline       = 15 * time.Minute
	loginTTL            = 10 * time.Minute
)

var (
	ErrLoginsOff    = errors.New("logins are off: the chart's logins.enabled is false")
	ErrUnknownLogin = errors.New("hatch can't log this in; it logs in only " + strings.Join(loginNames(), ", "))
)

// LoginView is what the API reports about one of the caller's logins. Harness
// names the login: an agent CLI or a forge. A forge's view adds the host it is
// linked at, or would be by default, the account it is linked as, the scopes
// its token has, and while it waits, the device code its owner enters there.
type LoginView struct {
	Harness   string     `json:"harness"`
	State     string     `json:"state"`
	URL       string     `json:"url,omitempty"`
	UserCode  string     `json:"userCode,omitempty"`
	Host      string     `json:"host,omitempty"`
	Account   string     `json:"account,omitempty"`
	Scopes    []string   `json:"scopes,omitempty"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

// LoginOutcome is what a finished login or logout leaves on the User's claim.
type LoginOutcome struct {
	State   string
	Account string
	Host    string
}

func loginNames() []string {
	names := make([]string, len(SharedLogins))
	for i, l := range SharedLogins {
		names[i] = l.Name
	}
	return names
}

// ParseLogin finds the shared login of the harness a route names.
func (c Config) ParseLogin(harness string) (Login, error) {
	if !c.Logins.Enabled {
		return Login{}, ErrLoginsOff
	}
	i := slices.IndexFunc(SharedLogins, func(l Login) bool { return l.Name == harness })
	if i < 0 {
		return Login{}, fmt.Errorf("%q: %w", harness, ErrUnknownLogin)
	}
	return SharedLogins[i], nil
}

// LoginJobName is the one login Job owner may have for a login.
func LoginJobName(owner workspace.Name, name string) string {
	return loginJobPrefix + string(owner) + "-" + name
}

func loginAnnotation(name, suffix string) string {
	return "hatch.harville.dev/login-" + name + suffix
}

// LoginRecord is the annotations of a User's login claim that keep a login's
// last outcome after its Job is gone. A forge's also keep the account and host
// it was linked as and at, or empty ones once it is unlinked; a failed link
// leaves them as they were, since the CLI keeps its last login.
func LoginRecord(l Login, o LoginOutcome, at time.Time) map[string]string {
	record := map[string]string{loginAnnotation(l.Name, ""): o.State, loginAnnotation(l.Name, "-at"): at.UTC().Format(time.RFC3339)}
	if l.IsForge() && o.State != LoginFailed {
		record[loginAnnotation(l.Name, "-account")] = o.Account
		record[loginAnnotation(l.Name, "-host")] = o.Host
	}
	return record
}

// LinkedHost is the host l is linked at on claim, or "" when none is recorded.
func LinkedHost(l Login, claim *corev1.PersistentVolumeClaim) string {
	if claim == nil || !l.IsForge() {
		return ""
	}
	if host := claim.Annotations[loginAnnotation(l.Name, "-host")]; login.ValidHost(host) {
		return host
	}
	return ""
}

func recorded(claim *corev1.PersistentVolumeClaim, l Login) LoginView {
	v := LoginView{Harness: l.Name, State: LoginNone}
	if l.IsForge() {
		v.Host, v.Scopes = l.Forge.DefaultHost, l.Forge.Scopes
	}
	if claim == nil {
		return v
	}
	switch state := claim.Annotations[loginAnnotation(l.Name, "")]; state {
	case LoginLoggedIn, LoginFailed, LoginNone:
		v.State = state
	}
	if at, err := time.Parse(time.RFC3339, claim.Annotations[loginAnnotation(l.Name, "-at")]); err == nil {
		v.UpdatedAt = &at
	}
	if host := LinkedHost(l, claim); host != "" {
		v.Host = host
	}
	if account := claim.Annotations[loginAnnotation(l.Name, "-account")]; v.State == LoginLoggedIn && login.ValidAccount(account) {
		v.Account = account
	}
	return v
}

// ViewLogin reports a login from the outcome recorded on the User's claim and
// the login Job, if any, with live the Job's pod's answer when it gave one. A
// login Job that ended with no outcome recorded since it started failed.
func ViewLogin(l Login, claim *corev1.PersistentVolumeClaim, job *batchv1.Job, live *login.Status) LoginView {
	rec := recorded(claim, l)
	if job == nil || job.Labels[workspace.LoginActionLabel] != string(LogIn) {
		return rec
	}
	var started *time.Time
	if !job.CreationTimestamp.IsZero() {
		at := job.CreationTimestamp.UTC()
		started = &at
	}
	if JobFinished(job) {
		if rec.UpdatedAt != nil && (started == nil || !rec.UpdatedAt.Before(started.Truncate(time.Second))) {
			return rec
		}
		failed := rec
		failed.State, failed.UpdatedAt, failed.Account = LoginFailed, started, ""
		return failed
	}
	v := LoginView{Harness: l.Name, State: LoginPending, UpdatedAt: started, Host: rec.Host, Scopes: rec.Scopes}
	if host := job.Annotations[LoginHostAnnotation]; l.IsForge() && login.ValidHost(host) {
		v.Host = host
	}
	if live != nil {
		v.State = string(live.State)
		if live.State == login.Pending {
			v.URL, v.UserCode = live.URL, live.UserCode
		}
	}
	return v
}

// LoginHost is the host a forge's login Job links it at.
func LoginHost(job *batchv1.Job) string {
	return job.Annotations[LoginHostAnnotation]
}

// LoginToken is the bearer token the API gave the login pod of job.
func LoginToken(job *batchv1.Job) string {
	for _, ct := range job.Spec.Template.Spec.Containers {
		for _, e := range ct.Env {
			if e.Name == LoginTokenEnv {
				return e.Value
			}
		}
	}
	return ""
}

// LoginJob renders the Job whose pod logs owner in to l, or out of it, with
// the workspace image under the workspace security context. A forge is linked
// or unlinked at host. It binds only l's file or directory from owner's login
// volume, as a workspace does, so the CLI's writes reach every workspace. Its
// pod carries the workspace label, so the workspace NetworkPolicy and
// admission checks hold it.
func (c Config) LoginJob(owner workspace.Name, l Login, action LoginAction, host, token string) (*batchv1.Job, error) {
	name := LoginJobName(owner, l.Name)
	if errs := validation.IsDNS1123Label(name); len(errs) > 0 {
		return nil, fmt.Errorf("login job %s: %s; a username of at most %d characters can log in from hatch", name, errs[0], validation.DNS1123LabelMaxLength-len(name)+len(owner))
	}
	pod, homeDir := c.helperPod()
	command := []string{"/usr/bin/tini", "--"}
	listen := []string{"hatch-login", "--listen", ":" + strconv.Itoa(login.Port)}
	var annotations map[string]string
	switch {
	case l.IsForge() && action == LogOut:
		command = append(command, l.Forge.LogoutCommand(host)...)
	case l.IsForge():
		command = slices.Concat(command, listen, []string{"--forge", l.Forge.Name, "--"}, l.Forge.LoginCommand(host))
	case action == LogOut:
		command = append(command, "hatch-login", "--logout", path.Join(homeDir, l.Home))
	default:
		command = slices.Concat(command, listen, []string{"--install", l.Install, "--"}, l.Command)
	}
	if l.IsForge() {
		annotations = map[string]string{LoginHostAnnotation: host}
	}
	ct := &pod.Containers[0]
	ct.Name, ct.Command = LoginJobContainer, command
	ct.Env = append(ct.Env, corev1.EnvVar{Name: LoginTokenEnv, Value: token})
	ct.Ports = []corev1.ContainerPort{{Name: "login", ContainerPort: login.Port}}
	bindLogins(&pod, ct, homeDir, owner, []Login{l})
	labels := map[string]string{workspace.LoginLabel: l.Name, workspace.LoginActionLabel: string(action)}
	return helperJob(name, owner, labels, annotations, pod, loginDeadline), nil
}

// helperPod is the pod of a Job the API runs for a User, such as a login:
// the workspace image under the workspace security context and RuntimeClass,
// with an empty home directory, which it returns.
func (c Config) helperPod() (corev1.PodSpec, string) {
	tmpl := c.Template.Spec.PodTemplate.Spec
	ws := tmpl.Containers[slices.IndexFunc(tmpl.Containers, func(ct corev1.Container) bool { return ct.Name == Container })]
	homeDir := ws.VolumeMounts[slices.IndexFunc(ws.VolumeMounts, func(m corev1.VolumeMount) bool { return m.Name == HomeVolume })].MountPath
	requests := corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("100m"), corev1.ResourceMemory: resource.MustParse("256Mi")}
	limits := corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("1"), corev1.ResourceMemory: resource.MustParse("1Gi")}
	homeSize := resource.MustParse("2Gi")
	pod := corev1.PodSpec{
		RestartPolicy:                corev1.RestartPolicyNever,
		AutomountServiceAccountToken: new(false),
		EnableServiceLinks:           new(false),
		SecurityContext:              tmpl.SecurityContext.DeepCopy(),
		ImagePullSecrets:             tmpl.ImagePullSecrets,
		NodeSelector:                 tmpl.NodeSelector,
		Affinity:                     tmpl.Affinity.DeepCopy(),
		Tolerations:                  tmpl.Tolerations,
		Containers: []corev1.Container{{
			Image: ws.Image,
			Env: []corev1.EnvVar{
				{Name: "HOME", Value: homeDir},
				{Name: "PATH", Value: path.Join(homeDir, ".local/bin") + ":/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"},
			},
			Resources:       corev1.ResourceRequirements{Requests: requests, Limits: limits},
			SecurityContext: ws.SecurityContext.DeepCopy(),
			VolumeMounts:    []corev1.VolumeMount{{Name: HomeVolume, MountPath: homeDir}},
		}},
		Volumes: []corev1.Volume{{Name: HomeVolume, VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{SizeLimit: &homeSize}}}},
	}
	if c.RuntimeClassName != "" {
		pod.RuntimeClassName = &c.RuntimeClassName
	}
	return pod, homeDir
}

// helperJob runs pod once for owner, for at most deadline, and leaves the
// finished Job for loginTTL. Its pod carries labels and the workspace label,
// so the workspace NetworkPolicy and admission checks hold it.
func helperJob(name string, owner workspace.Name, labels, annotations map[string]string, pod corev1.PodSpec, deadline time.Duration) *batchv1.Job {
	labels = maps.Clone(labels)
	labels[workspace.Label], labels[workspace.OwnerLabel] = "true", string(owner)
	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: name, Labels: labels, Annotations: annotations},
		Spec: batchv1.JobSpec{
			BackoffLimit:            new(int32(0)),
			ActiveDeadlineSeconds:   new(int64(deadline / time.Second)),
			TTLSecondsAfterFinished: new(int32(loginTTL / time.Second)),
			Template:                corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: labels}, Spec: pod},
		},
	}
}
