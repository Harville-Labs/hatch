package command

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

const (
	recordSuffix = ".json"
	outputSuffix = ".log"
	stderrSuffix = ".stderr.log"
	tempPrefix   = ".hatch-write-"
	maxRecord    = 1 << 20
)

var (
	errRecord = errors.New("not a command's record")
	ownFile   = regexp.MustCompile(`^(c[a-z2-7]{12})(\.json|\.log|\.stderr\.log)$`)
)

// record is what outlives the process that ran a command. It never holds what
// was typed or fed to the command.
type record struct {
	ID             string    `json:"id"`
	Command        string    `json:"command"`
	Directory      string    `json:"directory"`
	Terminal       bool      `json:"terminal,omitempty"`
	SeparateStderr bool      `json:"separateStderr,omitempty"`
	State          State     `json:"state"`
	ExitCode       *int      `json:"exitCode,omitempty"`
	Started        time.Time `json:"startedAt"`
	Ended          time.Time `json:"endedAt,omitzero"`
}

func parseRecord(id string, data []byte) (record, error) {
	var rec record
	if err := json.Unmarshal(data, &rec); err != nil {
		return record{}, fmt.Errorf("%w: %w", errRecord, err)
	}
	known := []State{Running, Exited, TimedOut, Stopped, Interrupted}
	if rec.ID != id || rec.Started.IsZero() || !slices.Contains(known, rec.State) || (rec.State == Exited) != (rec.ExitCode != nil) {
		return record{}, errRecord
	}
	return rec, nil
}

func (rec record) seconds(now time.Time) int {
	if !rec.Ended.IsZero() {
		now = rec.Ended
	}
	return max(int(now.Sub(rec.Started).Seconds()), 0)
}

// store keeps each command's record and output in dir, which holds nothing
// else.
type store struct{ dir string }

func (s store) path(id, suffix string) string { return filepath.Join(s.dir, id+suffix) }

func (s store) save(rec record) error {
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return replace(s.path(rec.ID, recordSuffix), data, 0o600)
}

func (s store) remove(id string) error {
	var errs []error
	for _, suffix := range []string{outputSuffix, stderrSuffix, recordSuffix} {
		if err := os.Remove(s.path(id, suffix)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s store) read(id string) (record, error) {
	f, err := os.Open(s.path(id, recordSuffix))
	if err != nil {
		return record{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxRecord))
	if err != nil {
		return record{}, err
	}
	return parseRecord(id, data)
}

// load answers the commands an earlier process recorded, oldest first. One
// that still ran then was cut off. It removes output that has no record.
func (s store) load() ([]record, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, e := range entries {
		if own := ownFile.FindStringSubmatch(e.Name()); own != nil {
			ids[own[1]] = ids[own[1]] || (own[2] == recordSuffix && e.Type().IsRegular())
		} else if temp, _ := filepath.Match(tempPrefix+"*", e.Name()); temp {
			_ = os.Remove(filepath.Join(s.dir, e.Name()))
		}
	}
	var records []record
	for id, recorded := range ids {
		err := errRecord
		var rec record
		if recorded {
			rec, err = s.read(id)
		}
		switch {
		case errors.Is(err, errRecord):
			_ = s.remove(id)
		case err == nil:
			records = append(records, s.settle(rec))
		}
	}
	slices.SortFunc(records, func(a, b record) int { return a.Started.Compare(b.Started) })
	return records, nil
}

func (s store) settle(rec record) record {
	if rec.State != Running {
		return rec
	}
	rec.State, rec.Ended = Interrupted, rec.Started
	if info, err := os.Stat(s.path(rec.ID, outputSuffix)); err == nil && info.ModTime().After(rec.Started) {
		rec.Ended = info.ModTime()
	}
	_ = s.save(rec)
	return rec
}
