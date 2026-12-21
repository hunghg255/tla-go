// The lost update, fixed with a sync.Mutex held across the read and write.
package mutex

import (
	"sync"

	"github.com/hunghg255/tla-go/tla"
)

var (
	mu       sync.Mutex
	count    int
	started  int
	finished int
)

func Increment() {
	if started == 2 {
		return
	}
	started++
	mu.Lock()
	seen := count
	tla.Yield()
	count = seen + 1
	mu.Unlock()
	finished++
}

func CountsEveryIncrement() bool {
	return count == finished
}
