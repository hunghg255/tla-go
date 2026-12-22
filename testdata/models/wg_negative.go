// want: runtime
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

import "sync"

var wg sync.WaitGroup

//tla:max_calls 2
func Finish() { wg.Done() }

//tla:max_calls 1
func Start() { wg.Add(1) }
