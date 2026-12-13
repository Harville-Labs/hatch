package control

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	corev1 "k8s.io/api/core/v1"
	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"
)

const (
	DefaultLogLines = 500
	MaxLogLines     = 5000
	MaxLogBytes     = 1 << 20
)

var ErrUnknownLogSource = errors.New("the workspace has no such container")

type LogsInput struct {
	Name      string `json:"name"`
	Container string `json:"container,omitempty"`
	Lines     int    `json:"lines,omitempty"`
}

// Logs names one container of a workspace's pod and how many of its last
// lines to read.
type Logs struct {
	Container string
	Lines     int64
}

// WorkspaceLogs is the end of one container's log, and the containers whose
// logs the workspace has.
type WorkspaceLogs struct {
	Container  string   `json:"container"`
	Containers []string `json:"containers"`
	Log        string   `json:"log"`
}

// LogSources lists the containers of sb's pod template, init containers
// first: every one runs in the owner's own pod. A login Job's pod isn't one
// of them, so a login code never reaches a log read.
func LogSources(sb *agentsv1beta1.Sandbox) []string {
	pod := sb.Spec.PodTemplate.Spec
	names := make([]string, 0, len(pod.InitContainers)+len(pod.Containers))
	for _, ct := range slices.Concat(pod.InitContainers, pod.Containers) {
		names = append(names, ct.Name)
	}
	return names
}

// ParseLogs reads the workspace container's log unless in names another of
// sb's containers, and bounds the lines.
func ParseLogs(sb *agentsv1beta1.Sandbox, in LogsInput) (Logs, error) {
	l := Logs{Container: defaultTo(in.Container, Container), Lines: DefaultLogLines}
	if sources := LogSources(sb); !slices.Contains(sources, l.Container) {
		return Logs{}, fmt.Errorf("%q: %w (containers: %s)", l.Container, ErrUnknownLogSource, strings.Join(sources, ", "))
	}
	switch {
	case in.Lines < 0:
		return Logs{}, fmt.Errorf("lines must be positive, at most %d", MaxLogLines)
	case in.Lines > 0:
		l.Lines = int64(min(in.Lines, MaxLogLines))
	}
	return l, nil
}

// LogOptions reads the last lines of the container, at most MaxLogBytes.
func (l Logs) LogOptions() *corev1.PodLogOptions {
	lines, limit := l.Lines, int64(MaxLogBytes)
	return &corev1.PodLogOptions{Container: l.Container, TailLines: &lines, LimitBytes: &limit}
}
