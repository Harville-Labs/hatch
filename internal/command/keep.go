package command

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"syscall"
)

const (
	maxRunning   = 32
	keptInternal = 10
	keptAnyway   = 5

	warnSpare  = "the home volume can't be written to, so it may be full. This output is in outputFile outside it instead, until the workspace restarts. Free space with run_command: df -h ~ shows how much is left, and du what uses it"
	warnNone   = "hatch couldn't keep this command's output, so none is shown: the disk may be full. The command itself runs. To see its output, send it to a file where there is room and read that with read_file"
	warnLost   = "some of this command's output is missing, because hatch couldn't write it to the disk, which may be full. hatch keeps what the command prints once there is room again. Free space with run_command, then run it again if you need what is missing"
	warnUnsure = "hatch couldn't write to the disk when this command ended, so it may have been full and the end of the output may be missing. Free space with run_command, then run it again if you need the rest"

	warnUnsearched = "waitFor got through only part of the output in this time, and %d bytes are left: call get_command with waitFor and since %d to search on"
)

type replaceFile func(path string, data []byte, mode fs.FileMode, unchanged func() error) error

type disk struct {
	replace replaceFile
	save    func(path string, data []byte) error
	create  func(path string) (*os.File, error)
	write   func(f *os.File, data []byte) (int, error)
}

var realDisk = disk{replace: replace, save: saveDurably, create: createLog, write: (*os.File).Write}

func saveDurably(path string, data []byte) error {
	if err := replace(path, data, 0o600, nil); err != nil {
		return err
	}
	return syncDirectoryOf(path)
}

func syncDirectoryOf(path string) error {
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil && !errors.Is(err, syscall.EINVAL) {
		return err
	}
	return nil
}

func createLog(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY|os.O_APPEND, 0o600)
}

type place struct {
	store  store
	output *os.File
	stderr *os.File
}

func (r *Runner) place(rec *record) (place, error) {
	home := r.store()
	p, homeErr := home.open(*rec)
	if homeErr == nil {
		return p, nil
	}
	spare, spareErr := r.spareStore()
	if spareErr == nil {
		if p, spareErr = spare.open(*rec); spareErr == nil {
			r.log().Warn("keep a command's output outside the home volume", "err", homeErr)
			return p, nil
		}
	}
	r.log().Warn("run a command without keeping its output", "err", errors.Join(homeErr, spareErr))
	rec.NoOutput = true
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	return place{store: home, output: null}, err
}

func (s store) open(rec record) (place, error) {
	p := place{store: s}
	var err error
	if s.spare == nil {
		err = os.MkdirAll(s.dir, 0o700)
	}
	if err == nil {
		err = s.save(rec)
	}
	if err == nil {
		p.output, err = s.disk.create(s.path(rec.ID, outputSuffix))
	}
	if err == nil && rec.SeparateStderr {
		if p.stderr, err = s.disk.create(s.path(rec.ID, stderrSuffix)); err != nil {
			err = errors.Join(err, p.output.Close())
		}
	}
	if err != nil {
		return place{}, errors.Join(err, s.remove(rec.ID))
	}
	return p, nil
}

func (r *Runner) store() store {
	if r.disk == nil {
		return store{dir: r.Dir, disk: &realDisk}
	}
	return store{dir: r.Dir, disk: r.disk}
}

func (r *Runner) spareStore() (store, error) {
	r.mu.Lock()
	defer r.unlock()
	if r.spare != nil && r.spare.isHere() {
		return *r.spare, nil
	}
	dir, err := os.MkdirTemp("", "hatch-commands-")
	if err != nil {
		return store{}, err
	}
	s := r.store()
	s.dir = dir
	if s.spare, err = os.Lstat(dir); err != nil {
		return store{}, err
	}
	r.spare = &s
	return s, nil
}

func (r *Runner) log() *slog.Logger {
	if r.Log == nil {
		return slog.Default()
	}
	return r.Log
}

func (r *Runner) makeRoom(internal bool) error {
	alive, same := 0, 0
	for _, j := range r.jobs {
		if !isClosed(j.gone) {
			alive++
		}
		if j.record.Internal == internal {
			same++
		}
	}
	if alive >= maxRunning {
		return fmt.Errorf("%w: %d commands already run here; stop one or wait for it", ErrInvalid, alive)
	}
	most := Kept
	if internal {
		most = keptInternal
	}
	for _, j := range r.over(internal) {
		if same >= most {
			r.forget(j)
			same--
		}
	}
	return nil
}

func (r *Runner) trim() {
	most := r.maxOutput
	if most == 0 {
		most = KeptOutput
	}
	over := r.over(false)
	total := int64(0)
	for _, j := range over {
		total += j.size()
	}
	for _, j := range over[:max(len(over)-keptAnyway, 0)] {
		if total > most {
			total -= j.size()
			r.forget(j)
		}
	}
}

func (r *Runner) over(internal bool) []*job {
	var over []*job
	for _, j := range r.jobs {
		if isClosed(j.gone) && j.record.Internal == internal {
			over = append(over, j)
		}
	}
	slices.SortStableFunc(over, func(a, b *job) int { return a.snapshot().Ended.Compare(b.snapshot().Ended) })
	return over
}

func (r *Runner) release(j *job) {
	r.mu.Lock()
	defer r.unlock()
	j.calls--
	if j.leaving {
		r.forget(j)
	}
}

func (r *Runner) forget(j *job) {
	if j.leaving = j.calls > 0; j.leaving {
		return
	}
	r.jobs = slices.DeleteFunc(r.jobs, func(other *job) bool { return other == j })
	r.dropped = append(r.dropped, j)
}

func (r *Runner) unlock() {
	dropped := r.dropped
	r.dropped = nil
	r.mu.Unlock()
	for _, j := range dropped {
		if err := j.remove(); err != nil {
			r.log().Warn("remove an old command's files", "err", err)
		}
	}
}

func (r *Runner) tend(j *job) {
	<-j.ended
	_, _ = r.all()
	<-j.gone
	j.saveAgain()
	r.mu.Lock()
	r.trim()
	r.unlock()
}
