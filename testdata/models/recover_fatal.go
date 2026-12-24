// want: runtime
// tlc: skip (recover is not translated to TLA+)
package m

import "sync"

// Go ends the program at an Unlock of an unlocked mutex: no recover stops it.

var (
	mu sync.Mutex
	n  int
)

func Unlock() {
	defer func() { recover() }()
	n++
	mu.Unlock()
}
