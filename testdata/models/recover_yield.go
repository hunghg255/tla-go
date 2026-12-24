// want: pass 24
// tlc: skip (recover is not translated to TLA+)
package m

import (
	"sync"

	"github.com/hunghg255/tla-go/tla"
)

// A call that panics after a pause still runs its deferred calls, and those
// of the functions it is in.

var (
	mu     sync.Mutex
	n      int
	failed int
)

//tla:max_calls 2
//tla:values bad false, true
func Work(bad bool) {
	defer func() {
		if recover() != nil {
			failed++
		}
	}()
	mu.Lock()
	defer mu.Unlock()
	was := n
	tla.Yield()
	if bad {
		panic("bad")
	}
	n = was + 1
}

func Counted() bool { return n+failed <= 2 }
