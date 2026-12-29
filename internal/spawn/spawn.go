// Package spawn hands an agent's work to a new machine and brings the result
// back: the order a machine finds when it starts, and the scripts that move a
// git working tree, uncommitted changes included, between two workspaces.
package spawn

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Harville-Labs/hatch/crew/task"
)

const (
	// OrderKey and BundleKey are the files of an order, beside the
	// workspace's MCP key.
	OrderKey  = "spawn.json"
	BundleKey = "work.bundle"

	// MaxBundle keeps an order within what one Kubernetes Secret holds.
	MaxBundle = 640 << 10

	maxOrder = 1000 << 10
)

var ErrOrder = errors.New("the prompt and the work to hand over are too much together; put the long part of the prompt in a file in the repository, or push the work to a branch")

// Order is what a spawned machine does first. Dir is under the work
// directory, and Start is the commit its agent begins from.
type Order struct {
	Task    task.ID `json:"task"`
	Harness string  `json:"harness"`
	Prompt  string  `json:"prompt"`
	Dir     string  `json:"dir,omitempty"`
	Start   string  `json:"start,omitempty"`
	Branch  string  `json:"branch,omitempty"`
	Setup   string  `json:"setup,omitempty"`
}

// Files are the order and its bundle, by the names a machine looks for.
func (o Order) Files(bundle []byte) (map[string][]byte, error) {
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(o); err != nil {
		return nil, err
	}
	if data.Len()+len(bundle) > maxOrder {
		return nil, ErrOrder
	}
	files := map[string][]byte{OrderKey: data.Bytes()}
	if len(bundle) > 0 {
		files[BundleKey] = bundle
	}
	return files, nil
}

var (
	//go:embed common.sh
	common string
	//go:embed work.sh
	work string
	//go:embed snapshot.sh
	snapshot string
	//go:embed prepare.sh
	prepare string
	//go:embed result.sh
	result string
	//go:embed apply.sh
	apply string
)

// Snapshot is the command that writes dir's work to out as info and, when
// origin lacks some of it, work.bundle.
func Snapshot(dir, out, name string) string { return command(work+snapshot, dir, out, name) }

// Result is the command that writes what the agent changed in dir to out as
// stat, patch and result.bundle.
func Result(dir, out string) string { return command(result, dir, out) }

// Apply is the command that merges a result bundle into dir's working tree and
// writes the files in conflict to out.
func Apply(dir, bundle, name, out string) string { return command(apply, dir, bundle, name, out) }

func command(script string, args ...string) string {
	return "set -- " + quote(args) + "\n" + common + script
}

func quote(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(quoted, " ")
}

// Info is what Snapshot found: the commit to start from, the repository's top
// directory, and its origin, or "" without one.
type Info struct {
	Start  string
	Top    string
	Origin string
}

var errInfo = errors.New("the workspace didn't say what it handed over")

func ParseInfo(raw string) (Info, error) {
	lines := strings.Split(strings.TrimSuffix(raw, "\n"), "\n")
	if len(lines) < 2 || lines[0] == "" || lines[1] == "" {
		return Info{}, fmt.Errorf("%w: %q", errInfo, raw)
	}
	info := Info{Start: lines[0], Top: lines[1]}
	if len(lines) > 2 {
		info.Origin = lines[2]
	}
	return info, nil
}
