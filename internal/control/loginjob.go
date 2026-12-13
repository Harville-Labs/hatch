package control

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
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

	LoginTokenEnv  = "HATCH_LOGIN_TOKEN"
	loginJobPrefix = "hatch-login-"
	loginDeadline  = 15 * time.Minute
	loginTTL       = 10 * time.Minute
)

var (
	ErrLoginsOff    = errors.New("logins are off: the chart's logins.enabled is false")
	ErrUnknownLogin = errors.New("hatch can't log this harness in; it logs in only " + joinHarnesses(loginHarnesses(), ", "))
)

// LoginView is what the API reports about one of the caller's logins.
type LoginView struct {
	Harness   string     `json:"harness"`
	State     string     `json:"state"`
	URL       string     `json:"url,omitempty"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

func loginHarnesses() []Harness {
	hs := make([]Harness, len(SharedLogins))
	for i, l := range SharedLogins {
		hs[i] = l.Harness
	}
	return hs
}

// ParseLogin finds the shared login of the harness a route names.
func (c Config) ParseLogin(harness string) (Login, error) {
	if !c.Logins.Enabled {
		return Login{}, ErrLoginsOff
	}
	i := slices.IndexFunc(SharedLogins, func(l Login) bool { return string(l.Harness) == harness })
	if i < 0 {
		return Login{}, fmt.Errorf("%q: %w", harness, ErrUnknownLogin)
	}
	return SharedLogins[i], nil
}

// LoginJobName is the one login Job owner may have for a harness.
func LoginJobName(owner workspace.Name, h Harness) string {
	return loginJobPrefix + string(owner) + "-" + string(h)
}

func loginRecordAnnotation(h Harness) string { return "hatch.harville.dev/login-" + string(h) }
func loginRecordedAtAnnotation(h Harness) string {
	return "hatch.harville.dev/login-" + string(h) + "-at"
}

// LoginRecord is the annotations of a User's login claim that keep a login's
// last outcome after its Job is gone.
func LoginRecord(h Harness, state string, at time.Time) map[string]string {
	return map[string]string{loginRecordAnnotation(h): state, loginRecordedAtAnnotation(h): at.UTC().Format(time.RFC3339)}
}

func recorded(claim *corev1.PersistentVolumeClaim, h Harness) LoginView {
	v := LoginView{Harness: string(h), State: LoginNone}
	if claim == nil {
		return v
	}
	switch state := claim.Annotations[loginRecordAnnotation(h)]; state {
	case LoginLoggedIn, LoginFailed, LoginNone:
		v.State = state
	}
	if at, err := time.Parse(time.RFC3339, claim.Annotations[loginRecordedAtAnnotation(h)]); err == nil {
		v.UpdatedAt = &at
	}
	return v
}

// ViewLogin reports a login from the outcome recorded on the User's claim and
// the login Job, if any, with live the Job's pod's answer when it gave one. A
// login Job that ended with no outcome recorded since it started failed.
func ViewLogin(h Harness, claim *corev1.PersistentVolumeClaim, job *batchv1.Job, live *login.Status) LoginView {
	rec := recorded(claim, h)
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
		return LoginView{Harness: string(h), State: LoginFailed, UpdatedAt: started}
	}
	v := LoginView{Harness: string(h), State: LoginPending, UpdatedAt: started}
	if live != nil {
		v.State, v.URL = string(live.State), live.URL
		if live.State != login.Pending {
			v.URL = ""
		}
	}
	return v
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

// LoginJob renders the Job whose pod logs owner in to l's harness, or out of
// it, with the workspace image under the workspace security context. It binds
// only l's file from owner's login volume, as a workspace does, so the CLI's
// writes reach every workspace. Its pod carries the workspace label, so the
// workspace NetworkPolicy and admission checks hold it.
func (c Config) LoginJob(owner workspace.Name, l Login, action LoginAction, token string) (*batchv1.Job, error) {
	name := LoginJobName(owner, l.Harness)
	if errs := validation.IsDNS1123Label(name); len(errs) > 0 {
		return nil, fmt.Errorf("login job %s: %s; a username of at most %d characters can log in from hatch", name, errs[0], validation.DNS1123LabelMaxLength-len(name)+len(owner))
	}
	tmpl := c.Template.Spec.PodTemplate.Spec
	i := slices.IndexFunc(tmpl.Containers, func(ct corev1.Container) bool { return ct.Name == Container })
	ws := tmpl.Containers[i]
	homeDir := ws.VolumeMounts[slices.IndexFunc(ws.VolumeMounts, func(m corev1.VolumeMount) bool { return m.Name == HomeVolume })].MountPath
	command := []string{"/usr/bin/tini", "--", "hatch-login"}
	if action == LogOut {
		command = append(command, "--logout", path.Join(homeDir, l.Home))
	} else {
		command = append(append(command, "--listen", ":"+strconv.Itoa(login.Port), "--install", l.Install, "--"), l.Command...)
	}
	requests := corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("100m"), corev1.ResourceMemory: resource.MustParse("256Mi")}
	limits := corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("1"), corev1.ResourceMemory: resource.MustParse("1Gi")}
	homeSize := resource.MustParse("2Gi")
	labels := map[string]string{
		workspace.Label:            "true",
		workspace.OwnerLabel:       string(owner),
		workspace.LoginLabel:       string(l.Harness),
		workspace.LoginActionLabel: string(action),
	}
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
			Name:    LoginJobContainer,
			Image:   ws.Image,
			Command: command,
			Env: []corev1.EnvVar{
				{Name: "HOME", Value: homeDir},
				{Name: "PATH", Value: path.Join(homeDir, ".local/bin") + ":/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"},
				{Name: LoginTokenEnv, Value: token},
			},
			Ports:           []corev1.ContainerPort{{Name: "login", ContainerPort: login.Port}},
			Resources:       corev1.ResourceRequirements{Requests: requests, Limits: limits},
			SecurityContext: ws.SecurityContext.DeepCopy(),
			VolumeMounts:    []corev1.VolumeMount{{Name: HomeVolume, MountPath: homeDir}},
		}},
		Volumes: []corev1.Volume{{Name: HomeVolume, VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{SizeLimit: &homeSize}}}},
	}
	if c.RuntimeClassName != "" {
		pod.RuntimeClassName = &c.RuntimeClassName
	}
	bindLogins(&pod, &pod.Containers[0], homeDir, owner, []Login{l})
	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: name, Labels: labels},
		Spec: batchv1.JobSpec{
			BackoffLimit:            new(int32(0)),
			ActiveDeadlineSeconds:   new(int64(loginDeadline / time.Second)),
			TTLSecondsAfterFinished: new(int32(loginTTL / time.Second)),
			Template:                corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: labels}, Spec: pod},
		},
	}, nil
}
