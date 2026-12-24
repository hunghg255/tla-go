// want: runtime
// tlc: skip (recover is not translated to TLA+)
package m

import "fmt"

// A deferred call that panics again with a value of its own does not turn
// a crash into a refusal.

var xs = []int{1}

//tla:values i 0, 1
func Get(i int) {
	defer func() {
		if r := recover(); r != nil {
			panic(fmt.Sprint("get: ", r))
		}
	}()
	xs[i]++
	if xs[i] > 2 {
		panic("too many")
	}
}
