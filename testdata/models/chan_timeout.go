// want: invariant NoTimeout
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

// The client gives up after 2s; the server sleeps 3s before it answers,
// so the client can time out.

import "time"

var reply = make(chan int, 1)
var outcome = ""

//tla:max_calls 1
func Client() {
	select {
	case <-reply:
		outcome = "reply"
	case <-time.After(2 * time.Second):
		outcome = "timeout"
	}
}

//tla:max_calls 1
func Server() {
	time.Sleep(3 * time.Second)
	reply <- 1
}

func NoTimeout() bool { return outcome != "timeout" }
