// Package command runs shell commands and reads and writes files in the
// workspace it serves, over HTTP and JSON. It does no authentication: wrap
// the Handler in your own.
package command

import (
	"errors"
	"fmt"
	"time"
)

const (
	DefaultTimeout = 10 * time.Minute
	MaxTimeout     = 24 * time.Hour
	MaxWait        = 60
	DefaultWait    = 45
	DefaultTyping  = 5

	MaxCommand = 64 << 10
	MaxContent = 512 << 10
	MaxInput   = 4 << 10
	MaxPattern = 1 << 10

	// Kept is how many commands a workspace keeps the records and output of.
	Kept = 50
	// KeptOutput is how many bytes of output it keeps of commands that are
	// over. The few that ended last stay, however much they wrote.
	KeptOutput = 256 << 20
)

var (
	ErrNotFound = fmt.Errorf("no such command here: hatch keeps the latest %d, with up to %d MiB of output, and list_commands shows them", Kept, KeptOutput>>20)
	ErrInvalid  = errors.New("invalid input")
	ErrMissing  = errors.New("no such file")
)

type State string

const (
	Running     State = "running"
	Exited      State = "exited"
	TimedOut    State = "timed-out"
	Stopped     State = "stopped"
	Interrupted State = "interrupted"
)

// RunInput is a command to run. Timeout is a Go duration, and Wait counts
// seconds; nil means DefaultWait. Internal marks a command of hatch's own, which
// List leaves out and which takes no room from the others. A workspace that
// predates it ignores it.
type RunInput struct {
	Command        string `json:"command"`
	Directory      string `json:"directory,omitempty"`
	Timeout        string `json:"timeout,omitempty"`
	Wait           *int   `json:"wait,omitempty"`
	Stdin          string `json:"stdin,omitempty"`
	Terminal       bool   `json:"terminal,omitempty"`
	SeparateStderr bool   `json:"separateStderr,omitempty"`
	WaitFor        string `json:"waitFor,omitempty"`
	Internal       bool   `json:"internal,omitempty"`
}

// Follow says what of a command to answer, and when. Since is a byte offset
// into its output; nil answers the output's start and end.
type Follow struct {
	Since   *int64 `json:"since,omitempty"`
	Wait    int    `json:"wait,omitempty"`
	WaitFor string `json:"waitFor,omitempty"`
	Stop    bool   `json:"stop,omitempty"`
}

// TypeInput is what to type into a command's terminal: Input, then Key, then
// Enter. Wait counts seconds; nil means DefaultTyping. Since is a byte offset
// into its output to answer from; nil answers from where the typing began.
type TypeInput struct {
	Input   string `json:"input,omitempty"`
	Key     string `json:"key,omitempty"`
	Enter   bool   `json:"enter,omitempty"`
	Since   *int64 `json:"since,omitempty"`
	Wait    *int   `json:"wait,omitempty"`
	WaitFor string `json:"waitFor,omitempty"`
}

type View struct {
	ID            string `json:"id" jsonschema:"what get_command and send_input take"`
	State         State  `json:"state" jsonschema:"running, exited, timed-out (killed at its timeout), stopped, or interrupted (cut off when the workspace slept or restarted)"`
	ExitCode      *int   `json:"exitCode,omitempty" jsonschema:"set once state is exited; 0 means success"`
	Matched       *bool  `json:"matched,omitempty" jsonschema:"whether the output matched waitFor; set when you gave one"`
	Output        string `json:"output" jsonschema:"stdout and stderr together as far as they got, or stdout alone with separateStderr; a long one keeps its start and end. With since, only what came after it"`
	Omitted       int64  `json:"omittedBytes,omitempty" jsonschema:"bytes left out of the middle of output; get_command with since, or read_file on outputFile, reads them"`
	NextOffset    *int64 `json:"nextOffset,omitempty" jsonschema:"pass it to get_command as since to read on from here"`
	Remaining     int64  `json:"remainingBytes,omitempty" jsonschema:"bytes already written after nextOffset that didn't fit; call again with since to read them"`
	Earlier       int64  `json:"earlierBytes,omitempty" jsonschema:"bytes printed after your last answer and before you typed, which output doesn't show; get_command with since earlierOffset reads them"`
	EarlierOffset *int64 `json:"earlierOffset,omitempty" jsonschema:"where those bytes start"`
	OutputFile    string `json:"outputFile" jsonschema:"the whole output, in the workspace; empty when hatch could keep none, as warning then says"`
	Stderr        string `json:"stderr,omitempty" jsonschema:"stderr, with separateStderr; a long one keeps its start and end"`
	StderrOmitted int64  `json:"stderrOmittedBytes,omitempty" jsonschema:"bytes left out of the middle of stderr"`
	StderrFile    string `json:"stderrFile,omitempty" jsonschema:"the whole stderr, in the workspace"`
	Seconds       int    `json:"seconds" jsonschema:"how long it has run, or ran"`
	Warning       string `json:"warning,omitempty" jsonschema:"what this answer may lack, and what to do about it"`
}

type Summary struct {
	ID        string    `json:"id" jsonschema:"what get_command and send_input take"`
	Command   string    `json:"command" jsonschema:"the start of the command"`
	Directory string    `json:"directory"`
	State     State     `json:"state" jsonschema:"running, exited, timed-out, stopped or interrupted"`
	ExitCode  *int      `json:"exitCode,omitempty"`
	Terminal  bool      `json:"terminal,omitempty" jsonschema:"it has a terminal, so send_input can type into it while it runs"`
	StartedAt time.Time `json:"startedAt"`
	Seconds   int       `json:"seconds" jsonschema:"how long it has run, or ran"`
}

type Listing struct {
	Commands []Summary `json:"commands" jsonschema:"newest first"`
	Omitted  int       `json:"omitted,omitempty" jsonschema:"older commands left out to keep the answer short"`
}

type ReadInput struct {
	Path   string `json:"path"`
	Offset int64  `json:"offset,omitempty"`
	Limit  int64  `json:"limit,omitempty"`
}

// LinesInput reads Lines lines from Line, counted from 1.
type LinesInput struct {
	Path  string `json:"path"`
	Line  int64  `json:"line,omitempty"`
	Lines int64  `json:"lines,omitempty"`
}

type File struct {
	Path       string `json:"path" jsonschema:"absolute path"`
	Size       int64  `json:"size" jsonschema:"the whole file's bytes"`
	Content    string `json:"content"`
	Encoding   string `json:"encoding" jsonschema:"utf-8, or base64 for a file that isn't text"`
	StartLine  int64  `json:"startLine,omitempty" jsonschema:"number of content's first line, when you read by line"`
	NextLine   int64  `json:"nextLine,omitempty" jsonschema:"line that reads on; absent at the end of the file"`
	NextOffset int64  `json:"nextOffset,omitempty" jsonschema:"offset that reads on; absent at the end of the file. When you read by line, only set if the line was too long for one answer: offset reads the rest of it"`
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

// Edit replaces OldText, which must occur once unless ReplaceAll is set.
type Edit struct {
	OldText    string `json:"oldText" jsonschema:"text to replace, exactly as the file holds it, indentation and line ends included; it must occur once, so add lines around it until it does"`
	NewText    string `json:"newText" jsonschema:"what replaces it; empty deletes it"`
	ReplaceAll bool   `json:"replaceAll,omitempty" jsonschema:"replace every occurrence"`
}

type EditInput struct {
	Path  string `json:"path"`
	Edits []Edit `json:"edits"`
}

type Edited struct {
	Path         string `json:"path" jsonschema:"absolute path"`
	Size         int64  `json:"size" jsonschema:"the file's bytes now"`
	Replacements int    `json:"replacements" jsonschema:"how many places changed"`
	Excerpt      string `json:"excerpt" jsonschema:"the changed lines as they are now, with line numbers and the lines around them"`
}
