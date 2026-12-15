package control

import (
	"errors"
	"path"
	"slices"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	hatchv1alpha1 "github.com/Harville-Labs/hatch/api/v1alpha1"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

// A Login is a login that every workspace of a User shares: the file, or with
// Dir the directory, at Home under the home directory is bound to Key on the
// User's login volume. A CLI that refreshes its login by rewriting it there
// then refreshes it for all of them. An agent CLI's Command logs it in from a
// login pod, after Install installs it there; a Forge's own commands link and
// unlink it at a host.
type Login struct {
	Name    string
	Home    string
	Key     string
	Dir     bool
	Command []string
	Install string
	Forge   login.Forge
}

// IsForge reports whether l links a git forge rather than an agent CLI.
func (l Login) IsForge() bool {
	return l.Forge.Name != ""
}

// SharedLogins are the logins a User's workspaces share. Codex isn't one: its
// docs forbid sharing auth.json between machines that run at once. A forge's
// whole config directory is shared, since gh and glab may replace its files.
var SharedLogins = append([]Login{{
	Name:    string(Claude),
	Home:    ".claude/.credentials.json",
	Key:     "claude/.credentials.json",
	Command: []string{"claude", "auth", "login"},
	Install: "curl -fsSL https://claude.ai/install.sh | bash",
}}, forgeLogins()...)

func forgeLogins() []Login {
	logins := make([]Login, len(login.Forges))
	for i, f := range login.Forges {
		logins[i] = Login{Name: f.Name, Home: f.Dir, Key: f.Name, Dir: true, Forge: f}
	}
	return logins
}

const (
	LoginVolume       = "login"
	LoginContainer    = "login"
	LoginJobContainer = "hatch-login"
	LoginClaimPrefix  = "hatch-login-"
	loginMount        = "/var/lib/hatch/login"
)

// Logins configures the per-User login volume.
type Logins struct {
	Enabled bool `json:"enabled"`
	// StorageClassName must provision ReadWriteMany volumes, since a User's workspaces run on any node.
	StorageClassName string            `json:"storageClassName"`
	Size             resource.Quantity `json:"size"`
}

func (l Logins) validate() []error {
	if !l.Enabled {
		return nil
	}
	var errs []error
	if l.StorageClassName == "" {
		errs = append(errs, errors.New("logins.storageClassName must name a StorageClass that provisions ReadWriteMany volumes"))
	}
	if l.Size.Sign() <= 0 {
		errs = append(errs, errors.New("logins.size must be a positive quantity such as 64Mi"))
	}
	return errs
}

// LoginClaim is the PersistentVolumeClaim that holds owner's shared logins.
func LoginClaim(owner workspace.Name) string {
	return LoginClaimPrefix + string(owner)
}

// LoginVolumeClaim builds user's login volume claim, which Kubernetes deletes
// with the User.
func (c Config) LoginVolumeClaim(user *hatchv1alpha1.User) *corev1.PersistentVolumeClaim {
	class := c.Logins.StorageClassName
	return &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:   LoginClaim(workspace.Name(user.Name)),
			Labels: map[string]string{workspace.OwnerLabel: user.Name},
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: hatchv1alpha1.GroupVersion.String(),
				Kind:       "User",
				Name:       user.Name,
				UID:        user.UID,
			}},
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
			StorageClassName: &class,
			Resources:        corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: c.Logins.Size}},
		},
	}
}

// loginScript takes the login volume's mount, the home directory, and then
// each login's Home and Key, with a directory's Home ending in a slash. It
// creates the shared file empty, which a CLI reads as logged out, and the home
// file and its directory as the workspace user, because kubelet would create a
// missing bind target as root. A login the workspace already had moves to an
// empty shared file or directory.
const loginScript = `set -eu
umask 077
volume=$1 home=$2
shift 2
while [ "$#" -gt 1 ]; do
  file=$home/$1 shared=$volume/$2
  shift 2
  case $file in
  */)
    file=${file%/}
    mkdir -p "$file" "$shared"
    if [ -z "$(ls -A "$shared")" ]; then cp -a "$file/." "$shared/"; fi
    continue
    ;;
  esac
  mkdir -p "${file%/*}" "${shared%/*}"
  [ -e "$shared" ] || : >"$shared"
  if [ ! -s "$shared" ] && [ -s "$file" ]; then cat "$file" >"$shared"; fi
  [ -e "$file" ] || : >"$file"
done
`

// withLogins binds each shared login file into the workspace container from
// the owner's login volume when logins are enabled, and removes the binding
// when they aren't. It replaces what an earlier call added, so it converges.
func (c Config) withLogins(sb *agentsv1beta1.Sandbox) {
	pod := &sb.Spec.PodTemplate.Spec
	pod.Volumes = slices.DeleteFunc(pod.Volumes, func(v corev1.Volume) bool { return v.Name == LoginVolume })
	pod.InitContainers = slices.DeleteFunc(pod.InitContainers, func(ct corev1.Container) bool { return ct.Name == LoginContainer })
	i := slices.IndexFunc(pod.Containers, func(ct corev1.Container) bool { return ct.Name == Container })
	if i < 0 {
		return
	}
	ct := &pod.Containers[i]
	ct.VolumeMounts = slices.DeleteFunc(ct.VolumeMounts, func(m corev1.VolumeMount) bool { return m.Name == LoginVolume })
	home := slices.IndexFunc(ct.VolumeMounts, func(m corev1.VolumeMount) bool { return m.Name == HomeVolume })
	owner := sb.Spec.PodTemplate.ObjectMeta.Labels[workspace.OwnerLabel]
	if !c.Logins.Enabled || home < 0 || owner == "" {
		return
	}
	bindLogins(pod, ct, ct.VolumeMounts[home].MountPath, workspace.Name(owner), SharedLogins)
}

// bindLogins binds each of logins into ct from owner's login volume, after an
// init container that creates the files as ct's user.
func bindLogins(pod *corev1.PodSpec, ct *corev1.Container, homeDir string, owner workspace.Name, logins []Login) {
	pod.Volumes = append(pod.Volumes, corev1.Volume{Name: LoginVolume, VolumeSource: corev1.VolumeSource{
		PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: LoginClaim(owner)},
	}})
	args := []string{"sh", "-c", loginScript, LoginContainer, loginMount, homeDir}
	for _, l := range logins {
		home := l.Home
		if l.Dir {
			home += "/"
		}
		args = append(args, home, l.Key)
		ct.VolumeMounts = append(ct.VolumeMounts, corev1.VolumeMount{Name: LoginVolume, MountPath: path.Join(homeDir, l.Home), SubPath: l.Key})
	}
	limits := corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("100m"), corev1.ResourceMemory: resource.MustParse("64Mi")}
	pod.InitContainers = append([]corev1.Container{{
		Name:            LoginContainer,
		Image:           ct.Image,
		Command:         args,
		Resources:       corev1.ResourceRequirements{Requests: limits, Limits: limits},
		SecurityContext: ct.SecurityContext.DeepCopy(),
		VolumeMounts: []corev1.VolumeMount{
			{Name: HomeVolume, MountPath: homeDir},
			{Name: LoginVolume, MountPath: loginMount},
		},
	}}, pod.InitContainers...)
}
