package release

import (
	"sync"
	"time"
)

// ProcessTasks is shared by the gateway's paid background workers. This gate
// must be initialized before dependency injection, since some providers schedule
// a sweep from their constructor. Waiting never cancels a claimed job.
var ProcessTasks Background

type Background struct {
	mu     sync.Mutex
	paused bool
	active int64
}

// Begin reserves a slot through completion, including queued work. Declining
// an iteration leaves the durable task untouched for the next active worker.
func (b *Background) Begin() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.paused {
		return false
	}
	b.active++
	return true
}
func (b *Background) Done() {
	b.mu.Lock()
	b.active--
	b.mu.Unlock()
}
func (b *Background) Quiesce() {
	b.mu.Lock()
	b.paused = true
	b.mu.Unlock()
}
func (b *Background) resume() {
	b.mu.Lock()
	b.paused = false
	b.mu.Unlock()
}
func (b *Background) state() (bool, int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.paused, b.active
}
func (b *Background) wait() {
	for {
		if _, active := b.state(); active == 0 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}
