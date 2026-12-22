// want: pass 8
// tlc: skip (sync.RWMutex is not translated to TLA+)
package m

// TryLock fails while readers hold the lock; TryRLock fails while a
// writer does.

import (
	"sync"

	"github.com/hunghg255/tla-go/tla"
)

var mu sync.RWMutex
var reading, writing = false, false
var bad = false

//tla:max_calls 1
func Read() {
	if !mu.TryRLock() {
		return
	}
	reading = true
	tla.Yield()
	reading = false
	mu.RUnlock()
}

//tla:max_calls 1
func Write() {
	if !mu.TryLock() {
		return
	}
	writing = true
	tla.Yield()
	writing = false
	mu.Unlock()
}

func Apart() bool { return !(reading && writing) }
