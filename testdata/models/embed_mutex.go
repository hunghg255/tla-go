// want: pass 14
// tlc: skip (a mutex in a struct is not translated to TLA+)
package m

// A struct that embeds its lock: c.Lock() is c.Mutex.Lock().

import (
	"sync"

	"github.com/hunghg255/tla-go/tla"
)

type Counter struct {
	sync.Mutex
	n, inside int
}

func (c *Counter) Inc() int {
	c.n++
	return c.n
}

type Service struct {
	*Counter // the lock is promoted through two levels
	name     string
}

var c = Counter{}
var svc = Service{Counter: &c, name: "svc"}
var calls = 0

//tla:max_calls 1
func Direct() {
	c.Lock()
	defer c.Unlock()
	c.inside++
	seen := c.n
	tla.Yield()
	c.n = seen + 1
	calls++
	c.inside--
}

//tla:max_calls 1
func Through() {
	svc.Lock()
	svc.inside++
	seen := svc.n
	tla.Yield()
	svc.n = seen
	svc.Inc()
	calls++
	svc.inside--
	svc.Unlock()
}

func Alone() bool   { return c.inside <= 1 }
func Counted() bool { return c.n == calls }
