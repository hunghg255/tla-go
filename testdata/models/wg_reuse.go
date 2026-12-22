// want: runtime
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

// The counter reaches zero and releases Wait; an Add before Wait returns
// makes Go panic: "WaitGroup is reused before previous Wait has returned".

import "sync"

var wg sync.WaitGroup

func init() { wg.Add(1) }

//tla:max_calls 1
func Waiter() { wg.Wait() }

//tla:max_calls 1
func Done() { wg.Done() }

//tla:max_calls 1
func Again() {
	wg.Add(1)
}
