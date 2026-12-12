package gateway

import (
	"sync"

	"github.com/tg123/sshpiper/libplugin"
)

const maxTrackedConnections = 4096

// offers remembers the last public key each connection offered. sshpiperd
// calls PublicKeyCallback for unsigned key queries and caches the result per
// (user, key), so a second consecutive call with the same user and key means
// the cache was reset by a partial success, which sshpiperd only grants after
// verifying the client's signature for that key.
type offers struct {
	mu    sync.Mutex
	last  map[string]string
	order []string
}

func (o *offers) repeated(conn libplugin.ConnMetadata, wireKey []byte) bool {
	offer := conn.User() + "\x00" + string(wireKey)
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.last == nil {
		o.last = make(map[string]string)
	}
	prev, seen := o.last[conn.UniqueID()]
	if !seen {
		if len(o.order) == maxTrackedConnections {
			delete(o.last, o.order[0])
			o.order = o.order[1:]
		}
		o.order = append(o.order, conn.UniqueID())
	}
	o.last[conn.UniqueID()] = offer
	return seen && prev == offer
}
