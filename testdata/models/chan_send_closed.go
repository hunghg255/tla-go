// want: runtime
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

// A send on a closed channel panics, even when the sender was blocked
// before the close.

var c = make(chan int)

//tla:max_calls 1
func Send() { c <- 1 }

//tla:max_calls 1
func Close() { close(c) }
