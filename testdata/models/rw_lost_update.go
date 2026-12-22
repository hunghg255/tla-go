// want: invariant Counted
// tlc: skip (sync.RWMutex is not translated to TLA+)
package m

// RLock does not keep two writers apart: both read the old count.

import (
	"sync"

	"github.com/hunghg255/tla-go/tla"
)

var mu sync.RWMutex
var count, calls = 0, 0

//tla:max_calls 2
func Inc() {
	mu.RLock()
	seen := count
	tla.Yield()
	count = seen + 1
	calls++
	mu.RUnlock()
}

func Counted() bool { return count == calls }
