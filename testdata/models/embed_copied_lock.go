// want: invariant Alone
// tlc: skip (a mutex in a struct is not translated to TLA+)
package m

// Enter has a value receiver, so each call locks a copy of the mutex and
// two calls run at once.

import (
	"sync"

	"github.com/hunghg255/tla-go/tla"
)

type Room struct{ sync.Mutex }

var room Room
var inside = 0

func (r Room) enter() bool { return r.TryLock() }

//tla:max_calls 2
func Enter() {
	if !room.enter() {
		return
	}
	inside++
	tla.Yield()
	inside--
}

func Alone() bool { return inside <= 1 }
