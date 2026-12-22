// want: invariant NotBoth
// tlc: skip (pointers to a mutex are not translated to TLA+)
package m

// cur.Lock() evaluates cur once: a call that waits for a still gets a
// after cur has moved to b.

import "sync"

var a, b sync.Mutex
var cur = &a
var both = false

func init() { a.Lock() }

//tla:max_calls 1
func Take() {
	cur.Lock()
	both = !a.TryLock() && cur == &b
}

//tla:max_calls 1
func Swap() {
	cur = &b
	a.Unlock()
}

func NotBoth() bool { return !both }
