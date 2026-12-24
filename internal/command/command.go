// Package command runs shell commands and reads and writes files in the
// workspace it serves, over HTTP and JSON. It does no authentication: wrap
// the Handler in your own.
package command

import (
	"errors"
	"time"
)

const (
	DefaultTimeout = 10 * time.Minute
	MaxTimeout     = 24 * time.Hour
	MaxWait        = 60
	DefaultWait    = 45

	MaxCommand = 64 << 10
	MaxContent = 512 << 10

	defaultRead = 64 << 10

	headOutput = 8 << 10
	tailOutput = 24 << 10
)

var (
	ErrNotFound = errors.New("no such command here: hatch keeps the latest ones until the workspace sleeps or restarts")
	ErrInvalid  = errors.New("invalid input")
	ErrMissing  = errors.New("no such file")
)

type State string

const (
	Running  State = "running"
	Exited   State = "exited"
	TimedOut State = "timed-out"
	Stopped  State = "stopped"
)

// RunInput is a command to run. Timeout is a Go duration, and Wait counts
// seconds; nil means DefaultWait.
type RunInput struct {
	Command   string `json:"command"`
	Directory string `json:"directory,omitempty"`
	Timeout   string `json:"timeout,omitempty"`
	Wait      *int   `json:"wait,omitempty"`
}

type View struct {
	ID         string `json:"id" jsonschema:"what get_command takes"`
	State      State  `json:"state" jsonschema:"running, exited, timed-out (killed at its timeout) or stopped"`
	ExitCode   *int   `json:"exitCode,omitempty" jsonschema:"set once state is exited; 0 means success"`
	Output     string `json:"output" jsonschema:"stdout and stderr together, as far as it got; a long one keeps its start and end"`
	Omitted    int64  `json:"omittedBytes,omitempty" jsonschema:"bytes left out of the middle of output; read_file on outputFile reads them"`
	OutputFile string `json:"outputFile" jsonschema:"the whole output, in the workspace"`
	Seconds    int    `json:"seconds" jsonschema:"how long it has run, or ran"`
}

type ReadInput struct {
	Path   string `json:"path"`
	Offset int64  `json:"offset,omitempty"`
	Limit  int64  `json:"limit,omitempty"`
}

type File struct {
	Path       string `json:"path" jsonschema:"absolute path"`
	Size       int64  `json:"size" jsonschema:"the whole file's bytes"`
	Content    string `json:"content"`
	Encoding   string `json:"encoding" jsonschema:"utf-8, or base64 for a file that isn't text"`
	NextOffset int64  `json:"nextOffset,omitempty" jsonschema:"offset that reads on; absent at the end of the file"`
}

type WriteInput struct {
	Path       string `json:"path"`
	Content    string `json:"content"`
	Encoding   string `json:"encoding,omitempty"`
	Append     bool   `json:"append,omitempty"`
	Executable bool   `json:"executable,omitempty"`
}

type Written struct {
	Path string `json:"path" jsonschema:"absolute path"`
	Size int64  `json:"size" jsonschema:"the file's bytes now"`
}
