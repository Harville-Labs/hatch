package control

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

// The chart's build Job runs BuildContainer as an init container, which
// builds the image with no credentials, then PushContainer, which pushes it
// and writes the pushed reference to its termination message.
const (
	BuildContainer       = "buildkit"
	PushContainer        = "push"
	BuildImageAnnotation = "hatch.harville.dev/image"
	pushSecretVolume     = "push-secret"
	MaxDockerfile        = 64 << 10

	BuildRunning   = "running"
	BuildSucceeded = "succeeded"
	BuildFailed    = "failed"
)

var (
	ErrBuildsOff      = errors.New("image builds are off: the chart's images.buildRepository is empty; ask your hatch administrator to set it and images.pushSecret")
	ErrDockerfileSize = fmt.Errorf("the Dockerfile is over %d KiB", MaxDockerfile>>10)
	ErrBuildContext   = errors.New("context.url must be an https Git URL without credentials, query or fragment, and context.ref and context.path may hold only letters, digits, '.', '_', '-' and '/', without '..'")

	gitName = regexp.MustCompile(`^[A-Za-z0-9._/-]*$`)
	digest  = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

type BuildInput struct {
	Dockerfile string        `json:"dockerfile" jsonschema:"the Dockerfile's text; the stage it builds must start FROM the hatch workspace base image"`
	Context    *BuildContext `json:"context,omitempty" jsonschema:"a Git repository to build in; empty means an empty build context"`
}

type BuildContext struct {
	URL  string `json:"url" jsonschema:"https Git URL, such as https://github.com/example/app.git"`
	Ref  string `json:"ref,omitempty" jsonschema:"branch, tag or commit; empty means the default branch"`
	Path string `json:"path,omitempty" jsonschema:"directory in the repository to build in; empty means its root"`
}

type BuildStatusInput struct {
	Build string `json:"build" jsonschema:"the build's name, as build_image reported it"`
}

type Build struct {
	Dockerfile string
	// Context is a BuildKit Git context, URL#ref:path, or empty.
	Context string
	// Image is the repository and tag to push to.
	Image string
}

// BuildOutput is what a build Job's pod reports: the reference its push
// container wrote, and the end of its log.
type BuildOutput struct {
	Pushed string
	Log    string
}

type BuildView struct {
	Build   string `json:"build" jsonschema:"the build's name, for build_status"`
	State   string `json:"state" jsonschema:"running, succeeded or failed"`
	Image   string `json:"image,omitempty" jsonschema:"the built image pinned by digest, for update_workspace or create_workspace"`
	Message string `json:"message,omitempty"`
	Log     string `json:"log" jsonschema:"the end of the build log"`
}

func (c Config) ParseBuild(owner workspace.Name, in BuildInput) (Build, error) {
	if c.Images.BuildRepository == "" {
		return Build{}, ErrBuildsOff
	}
	if len(in.Dockerfile) > MaxDockerfile {
		return Build{}, ErrDockerfileSize
	}
	if err := checkBase(in.Dockerfile, c.Images.BuildBase); err != nil {
		return Build{}, err
	}
	context, err := parseContext(in.Context)
	if err != nil {
		return Build{}, err
	}
	sum := sha256.Sum256([]byte(in.Dockerfile + "\x00" + context))
	tag := string(owner) + "-" + hex.EncodeToString(sum[:])[:12]
	return Build{Dockerfile: in.Dockerfile, Context: context, Image: c.Images.BuildRepository + ":" + tag}, nil
}

func parseContext(in *BuildContext) (string, error) {
	if in == nil {
		return "", nil
	}
	u, err := url.Parse(in.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || strings.ContainsAny(in.URL, "# ") {
		return "", ErrBuildContext
	}
	for _, s := range []string{in.Ref, in.Path} {
		if !gitName.MatchString(s) || strings.Contains(s, "..") || strings.HasPrefix(s, "/") {
			return "", ErrBuildContext
		}
	}
	if in.Ref == "" && in.Path == "" {
		return in.URL, nil
	}
	return in.URL + "#" + in.Ref + ":" + in.Path, nil
}

// BuildJob renders the Job that builds b for owner from the chart's template.
// Its pod carries the workspace label, so the workspace NetworkPolicy and
// admission checks hold it to a workspace's isolation.
func (c Config) BuildJob(owner workspace.Name, b Build) *batchv1.Job {
	job := c.Build.DeepCopy()
	labels := map[string]string{workspace.Label: "true", workspace.BuildLabel: "true", workspace.OwnerLabel: string(owner)}
	job.ObjectMeta = metav1.ObjectMeta{
		GenerateName: "hatch-build-",
		Labels:       labels,
		Annotations:  map[string]string{BuildImageAnnotation: b.Image},
	}
	pod := &job.Spec.Template
	if pod.Labels == nil {
		pod.Labels = map[string]string{}
	}
	maps.Copy(pod.Labels, labels)
	if c.RuntimeClassName != "" {
		pod.Spec.RuntimeClassName = &c.RuntimeClassName
	}
	env := []corev1.EnvVar{
		{Name: "HATCH_DOCKERFILE", Value: b.Dockerfile},
		{Name: "HATCH_CONTEXT", Value: b.Context},
		{Name: "HATCH_IMAGE", Value: b.Image},
	}
	if c.Builds.InsecureRegistry {
		env = append(env, corev1.EnvVar{Name: "HATCH_INSECURE_REGISTRY", Value: strings.SplitN(c.Images.BuildRepository, "/", 2)[0]})
	}
	for _, list := range [][]corev1.Container{pod.Spec.InitContainers, pod.Spec.Containers} {
		for i := range list {
			list[i].Env = append(list[i].Env, env...)
			if list[i].Name == PushContainer && c.Builds.InsecureRegistry {
				list[i].Args = append(list[i].Args, "--insecure")
			}
		}
	}
	for i := range pod.Spec.Volumes {
		if v := &pod.Spec.Volumes[i]; v.Name == pushSecretVolume {
			v.Secret.SecretName = c.Images.PushSecret
		}
	}
	return job
}

// OwnsBuild reports whether job is a build of owner's.
func OwnsBuild(job *batchv1.Job, owner workspace.Name) bool {
	return job != nil && job.Labels[workspace.BuildLabel] == "true" && job.Labels[workspace.OwnerLabel] == string(owner)
}

func BuildFinished(job *batchv1.Job) bool {
	return condition(job, batchv1.JobComplete) != nil || condition(job, batchv1.JobFailed) != nil
}

func ViewBuild(job *batchv1.Job, out BuildOutput) BuildView {
	v := BuildView{Build: job.Name, State: BuildRunning, Log: out.Log,
		Message: "still building; call build_status with this build to keep waiting"}
	if failed := condition(job, batchv1.JobFailed); failed != nil {
		v.State, v.Message = BuildFailed, strings.TrimSpace(failed.Reason+": "+failed.Message)
		return v
	}
	if condition(job, batchv1.JobComplete) == nil {
		return v
	}
	repository := repositoryOf(job.Annotations[BuildImageAnnotation])
	pushed := strings.TrimSpace(out.Pushed)
	if d, ok := strings.CutPrefix(pushed, repository+"@"); !ok || !digest.MatchString(d) {
		v.State, v.Message = BuildFailed, fmt.Sprintf("the push reported %q, not an image of %s pinned by digest", pushed, repository)
		return v
	}
	v.State, v.Image, v.Message = BuildSucceeded, pushed, "call update_workspace or create_workspace with image to use it"
	return v
}

func condition(job *batchv1.Job, t batchv1.JobConditionType) *batchv1.JobCondition {
	for i, c := range job.Status.Conditions {
		if c.Type == t && c.Status == corev1.ConditionTrue {
			return &job.Status.Conditions[i]
		}
	}
	return nil
}

func repositoryOf(image string) string {
	slash := strings.LastIndex(image, "/")
	if colon := strings.LastIndex(image, ":"); colon > slash {
		return image[:colon]
	}
	return image
}
