// want: unsupported
// tlc: skip (interfaces are not translated to TLA+)
package m

// A lock behind an interface: tla-go does not run it.

import "sync"

var mu sync.Locker = &sync.Mutex{}

var n int

func Inc() {
	mu.Lock()
	n = 1
	mu.Unlock()
}

func Small() bool { return n < 2 }
