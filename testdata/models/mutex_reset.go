// want: invariant Once
// tlc: skip (pointers to a mutex are not translated to TLA+)
package m

// Assigning a struct replaces the lock's state in place: a pointer to the
// lock sees it, so the lock can be taken twice.

import "sync"

type Box struct {
	mu sync.Mutex
	n  int
}

var box Box
var p = &box.mu
var saved = map[string]Box{"a": {}}
var locks = 0

//tla:max_calls 2
func Lock() {
	if p.TryLock() {
		locks++
	}
}

//tla:max_calls 1
func Reset() { box = Box{} }

func Once() bool { return locks <= 1 }
