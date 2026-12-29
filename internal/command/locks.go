package command

import (
	"path/filepath"
	"sync"
)

type locks struct {
	mu   sync.Mutex
	held map[string]*fileLock
}

type fileLock struct {
	sync.Mutex
	users int
}

func (l *locks) lock(path string) (unlock func()) {
	l.mu.Lock()
	f := l.held[path]
	if f == nil {
		if l.held == nil {
			l.held = map[string]*fileLock{}
		}
		f = &fileLock{}
		l.held[path] = f
	}
	f.users++
	l.mu.Unlock()
	f.Lock()
	return func() {
		f.Unlock()
		l.mu.Lock()
		defer l.mu.Unlock()
		if f.users--; f.users == 0 {
			delete(l.held, path)
		}
	}
}

func (r *Runner) lockTarget(path string) (target string, unlock func()) {
	path = r.resolve(path)
	for {
		target = realPath(path)
		unlock = r.files.lock(target)
		if realPath(path) == target {
			return target, unlock
		}
		unlock()
	}
}

func realPath(path string) string {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		return target
	}
	dir := filepath.Dir(path)
	if dir == path {
		return path
	}
	return filepath.Join(realPath(dir), filepath.Base(path))
}
