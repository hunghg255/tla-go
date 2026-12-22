// want: runtime
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

var c = make(chan int)

//tla:max_calls 2
func Stop() { close(c) }
