// want: pass 35
// tlc: skip (sync.RWMutex is not translated to TLA+)
package m

// A cache that embeds a sync.RWMutex.

import (
	"sync"

	"github.com/hunghg255/tla-go/tla"
)

type Cache struct {
	sync.RWMutex
	data     map[string]int
	version  int
	mismatch bool
}

var cache = Cache{data: map[string]int{}}

//tla:max_calls 2
func Get() {
	cache.RLock()
	defer cache.RUnlock()
	v := cache.version
	tla.Yield()
	if cache.data["a"] != v {
		cache.mismatch = true
	}
}

//tla:max_calls 1
func Put() {
	cache.Lock()
	cache.version++
	tla.Yield()
	cache.data["a"] = cache.version
	cache.Unlock()
}

func Consistent() bool { return !cache.mismatch }
