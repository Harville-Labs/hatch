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
	lostCommand  = "(unknown: hatch lost this command's record when the workspace stopped)"
)

var (
	errRecord = errors.New("not a command's record")
	ownFile   = regexp.MustCompile(`^(c[a-z2-7]{12})(\.json|\.log|\.stderr\.log)$`)
)

type record struct {
	ID             string    `json:"id"`
	Command        string    `json:"command"`
	Directory      string    `json:"directory"`
	Terminal       bool      `json:"terminal,omitempty"`
	SeparateStderr bool      `json:"separateStderr,omitempty"`
	Internal       bool      `json:"internal,omitempty"`
	NoOutput       bool      `json:"noOutput,omitempty"`
	OutputLost     bool      `json:"outputLost,omitempty"`
	EndUnsure      bool      `json:"endUnsure,omitempty"`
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

type store struct {
	dir   string
	spare fs.FileInfo
	disk  *disk
}

type loaded struct {
	record  record
	changed bool
}

func (s store) path(id, suffix string) string { return filepath.Join(s.dir, id+suffix) }

func (s store) isHere() bool {
	if s.spare == nil {
		return true
	}
	now, err := os.Lstat(s.dir)
	return err == nil && now.IsDir() && now.Mode().Perm() == s.spare.Mode().Perm() && os.SameFile(now, s.spare)
}

func (s store) save(rec record) error {
	if !s.isHere() {
		return fmt.Errorf("%s was deleted or replaced", s.dir)
	}
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return s.disk.save(s.path(rec.ID, recordSuffix), data)
}

func (s store) remove(id string) error {
	if !s.isHere() {
		return nil
	}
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

func (s store) load() ([]loaded, error) {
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
	var all []loaded
	for id, recorded := range ids {
		err := errRecord
		var rec record
		if recorded {
			rec, err = s.read(id)
		}
		if err == nil {
			settled := s.settle(rec)
			all = append(all, loaded{settled, settled.State != rec.State})
		} else if errors.Is(err, errRecord) {
			if rec, ok := s.salvage(id); ok {
				all = append(all, loaded{rec, true})
			} else {
				_ = s.remove(id)
			}
		}
	}
	slices.SortFunc(all, func(a, b loaded) int { return a.record.Started.Compare(b.record.Started) })
	return all, nil
}

func (s store) settle(rec record) record {
	if rec.State != Running {
		return rec
	}
	rec.State, rec.Ended = Interrupted, rec.Started
	if info, err := os.Stat(s.path(rec.ID, outputSuffix)); err == nil && info.ModTime().After(rec.Started) {
		rec.Ended = info.ModTime()
	}
	return rec
}

func (s store) salvage(id string) (record, bool) {
	rec := record{ID: id, Command: lostCommand, State: Interrupted}
	size := int64(0)
	for _, suffix := range []string{outputSuffix, stderrSuffix} {
		info, err := os.Stat(s.path(id, suffix))
		if err != nil {
			continue
		}
		size += info.Size()
		rec.SeparateStderr = suffix == stderrSuffix
		if info.ModTime().After(rec.Started) {
			rec.Started, rec.Ended = info.ModTime(), info.ModTime()
		}
	}
	return rec, size > 0
}
