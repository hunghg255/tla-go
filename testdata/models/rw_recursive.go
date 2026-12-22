// want: deadlock
// tlc: skip (sync.RWMutex is not translated to TLA+)
// flags: --check-deadlock
package m

// A reader that takes RLock twice deadlocks with a writer that comes in
// between: Go makes new readers wait for a waiting writer, and the writer
// waits for the first RLock.

import (
	"sync"

	"github.com/hunghg255/tla-go/tla"
)

var mu sync.RWMutex
var n = 0

//tla:max_calls 1
func Report() {
	mu.RLock()
	tla.Yield()
	mu.RLock() // as when a helper that takes the lock is called with it held
	_ = n
	mu.RUnlock()
	mu.RUnlock()
}

//tla:max_calls 1
func Bump() {
	mu.Lock()
	n++
	mu.Unlock()
}
