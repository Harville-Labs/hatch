package gateway

import (
	"maps"
	"sync"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

// sessions maps each connection to the login the gateway last accepted on it
// and, once sshpiperd starts its pipe, keeps that login as an open session
// until the pipe ends. sshpiperd asks about each key a client offers, and the
// client signs with the last one the gateway accepted, so the last accepted
// login is the one the pipe carries.
type sessions struct {
	mu       sync.Mutex
	accepted recent[workspace.Session]
	open     map[string]workspace.Session
}

func (s *sessions) accept(id string, login workspace.Session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.accepted.swap(id, login)
}

// start marks id's last accepted login as open and returns it.
func (s *sessions) start(id string) (workspace.Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	login, ok := s.accepted.get(id)
	if !ok {
		return workspace.Session{}, false
	}
	if s.open == nil {
		s.open = make(map[string]workspace.Session)
	}
	s.open[id] = login
	return login, true
}

func (s *sessions) end(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.open, id)
}

func (s *sessions) snapshot() map[string]workspace.Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.open)
}
