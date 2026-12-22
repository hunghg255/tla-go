// want: pass 35
// tlc: skip (sync.RWMutex is not translated to TLA+)
package m

// Readers share an RWMutex; a writer has it alone.

import (
	"sync"

	"github.com/hunghg255/tla-go/tla"
)

var mu sync.RWMutex
var readers, writers = 0, 0
var value = 0

//tla:max_calls 2
func Read() {
	mu.RLock()
	readers++
	tla.Yield()
	_ = value
	readers--
	mu.RUnlock()
}

//tla:max_calls 1
func Write() {
	mu.Lock()
	writers++
	tla.Yield()
	value++
	writers--
	mu.Unlock()
}

func Exclusive() bool { return writers == 0 || (writers == 1 && readers == 0) }
