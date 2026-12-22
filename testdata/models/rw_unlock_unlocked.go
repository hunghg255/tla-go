// want: runtime
// tlc: skip (sync.RWMutex is not translated to TLA+)
package m

import "sync"

var mu sync.RWMutex

//tla:max_calls 1
func Read() {
	mu.RLock()
	mu.RUnlock()
	mu.RUnlock()
}
