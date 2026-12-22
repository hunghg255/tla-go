// want: deadlock
// flags: --check-deadlock
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

// Each call waits for the other's message first.

var ping = make(chan int)
var pong = make(chan int)

//tla:max_calls 1
func A() {
	<-pong
	ping <- 1
}

//tla:max_calls 1
func B() {
	<-ping
	pong <- 1
}
