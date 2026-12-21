// want: pass 8
package m

import (
	"sync"

	"github.com/hunghg255/tla-go/tla"
)

var mu sync.Mutex
var balance = 0
var calls = 0

func Deposit() {
	if calls == 2 {
		return
	}
	calls++
	mu.Lock()
	defer mu.Unlock()
	b := balance
	tla.Yield()
	balance = b + 1
}

func NoLostDeposit() bool {
	return balance <= calls
}
