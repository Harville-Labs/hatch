package control

import (
	"regexp"
	"strings"

	corev1 "k8s.io/api/core/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
)

const (
	// ImageAnnotation records whether a workspace follows hatch's default
	// images or keeps the image it was given: ImageDefault or ImagePinned.
	ImageAnnotation = "hatch.harville.dev/image-policy"
	ImagePinned     = "pinned"
	// ImageDefault is ImageAnnotation's value for a workspace that follows
	// the default, and the image update_workspace takes to make it follow.
	ImageDefault = "default"
)

var releaseTag = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// FollowsDefault reports whether sb runs the chart template's images and
// moves to new ones when hatch is upgraded. A workspace created without an
// image, or updated to ImageDefault, follows; one given an image keeps it. A
// workspace from before ImageAnnotation follows when its image is a release
// tag, such as v0.1.4, of the template image's repository: a release gave
// that image to every workspace created without one. Warm pool workspaces
// never follow.
func (c Config) FollowsDefault(sb *agentsv1beta1.Sandbox) bool {
	switch sb.Annotations[ImageAnnotation] {
	case ImageDefault:
		return true
	case ImagePinned:
		return false
	}
	return !Requested(sb) && c.isRelease(imageOf(sb))
}

func (c Config) isRelease(image string) bool {
	tag, ok := strings.CutPrefix(image, repositoryOf(c.TemplateImage())+":")
	return ok && releaseTag.MatchString(tag)
}

// Follow returns sb with ImageAnnotation recorded and, when it follows the
// default, every container on the template's image, and whether that changed
// anything. A warm pool workspace is returned unchanged.
func (c Config) Follow(sb *agentsv1beta1.Sandbox) (*agentsv1beta1.Sandbox, bool) {
	if Requested(sb) {
		return sb, false
	}
	next := sb.DeepCopy()
	if c.FollowsDefault(sb) {
		c.followDefault(next)
	} else {
		annotate(next, ImageAnnotation, ImagePinned)
	}
	return next, !imagesEqual(sb, next) || sb.Annotations[ImageAnnotation] != next.Annotations[ImageAnnotation]
}

// DefaultPending reports whether sb follows the default but its pod template
// names other images than the chart's template.
func (c Config) DefaultPending(sb *agentsv1beta1.Sandbox) bool {
	if !c.FollowsDefault(sb) {
		return false
	}
	next := sb.DeepCopy()
	c.followDefault(next)
	return !imagesEqual(sb, next)
}

func (c Config) followDefault(sb *agentsv1beta1.Sandbox) {
	annotate(sb, ImageAnnotation, ImageDefault)
	defaults := containerImages(c.Template.Spec.PodTemplate.Spec)
	for i := range sb.Spec.PodTemplate.Spec.Containers {
		ct := &sb.Spec.PodTemplate.Spec.Containers[i]
		if image, ok := defaults[ct.Name]; ok {
			ct.Image = image
		}
	}
}

func (c Config) pin(sb *agentsv1beta1.Sandbox, image string) {
	annotate(sb, ImageAnnotation, ImagePinned)
	for i := range sb.Spec.PodTemplate.Spec.Containers {
		if ct := &sb.Spec.PodTemplate.Spec.Containers[i]; ct.Name == Container {
			ct.Image = image
		}
	}
}

// containerImages maps each container of a pod spec to its image.
func containerImages(spec corev1.PodSpec) map[string]string {
	images := make(map[string]string, len(spec.Containers))
	for _, ct := range spec.Containers {
		images[ct.Name] = ct.Image
	}
	return images
}

// Outdated reports whether a pod runs other images than the pod template it
// was made from now names. An admission webhook may pin a tag by appending
// its digest, so a running image counts as the template's when it starts
// with the template's image and an @.
func Outdated(template, pod corev1.PodSpec) bool {
	running := containerImages(pod)
	for name, image := range containerImages(template) {
		got, ok := running[name]
		if ok && got != image && !strings.HasPrefix(got, image+"@") {
			return true
		}
	}
	return false
}

func imageOf(sb *agentsv1beta1.Sandbox) string {
	return containerImages(sb.Spec.PodTemplate.Spec)[Container]
}

func imagesEqual(a, b *agentsv1beta1.Sandbox) bool {
	x, y := containerImages(a.Spec.PodTemplate.Spec), containerImages(b.Spec.PodTemplate.Spec)
	for name, image := range x {
		if y[name] != image {
			return false
		}
	}
	return len(x) == len(y)
}

func annotate(sb *agentsv1beta1.Sandbox, key, value string) {
	if sb.Annotations == nil {
		sb.Annotations = map[string]string{}
	}
	sb.Annotations[key] = value
}
