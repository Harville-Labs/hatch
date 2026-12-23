package gateway

import (
	"sync"

	"github.com/tg123/sshpiper/libplugin"
)

const maxTrackedConnections = 4096

type recent[V any] struct {
	values map[string]V
	order  []string
}

func (r *recent[V]) swap(id string, v V) (V, bool) {
	if r.values == nil {
		r.values = make(map[string]V)
	}
	prev, seen := r.values[id]
	if !seen {
		if len(r.order) == maxTrackedConnections {
			delete(r.values, r.order[0])
			r.order = r.order[1:]
		}
		r.order = append(r.order, id)
	}
	r.values[id] = v
	return prev, seen
}

func (r *recent[V]) get(id string) (V, bool) {
	v, ok := r.values[id]
	return v, ok
}

type offers struct {
	mu   sync.Mutex
	last recent[string]
}

func (o *offers) repeated(conn libplugin.ConnMetadata, wireKey []byte) bool {
	offer := conn.User() + "\x00" + string(wireKey)
	o.mu.Lock()
	defer o.mu.Unlock()
	prev, seen := o.last.swap(conn.UniqueID(), offer)
	return seen && prev == offer
}
