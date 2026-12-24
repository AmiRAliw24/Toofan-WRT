package env

import (
	"sync/atomic"
	"time"
)

// Somebody is looking at the panel: every signed-in request and every tick
// of a live stream says so. Samplers that exist only to feed the screen can
// then rest while nobody watches.
var watchedAt atomic.Int64

const watchFor = 15 * time.Second

func MarkWatched() { watchedAt.Store(time.Now().UnixNano()) }

func Watched() bool {
	at := watchedAt.Load()
	return at != 0 && time.Since(time.Unix(0, at)) < watchFor
}
