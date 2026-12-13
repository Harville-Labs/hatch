package api

import (
	"sync"

	"github.com/Harville-Labs/hatch/internal/workspace"
)

// slots bounds long-lived calls, per User and in all.
type slots struct {
	perUser, total int

	mu     sync.Mutex
	byUser map[workspace.Name]int
	used   int
}

func (s *slots) acquire(user workspace.Name) (release func(), ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byUser == nil {
		s.byUser = map[workspace.Name]int{}
	}
	if s.used >= s.total || s.byUser[user] >= s.perUser {
		return nil, false
	}
	s.used++
	s.byUser[user]++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.used--
		s.byUser[user]--
		if s.byUser[user] == 0 {
			delete(s.byUser, user)
		}
	}, true
}
