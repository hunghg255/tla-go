// want: pass 6
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

// An unbuffered send completes only together with a receive: after the
// handoff, the sender knows the receiver has the value.

var c = make(chan int)
var handedOff, received = false, false

//tla:max_calls 1
//tla:fair
func Send() {
	c <- 1
	handedOff = true
}

//tla:max_calls 1
//tla:fair
func Recv() {
	<-c
	received = true
}

// An unbuffered channel holds nothing: the value goes from hand to hand.
func Empty() bool { return len(c) == 0 && cap(c) == 0 }

// Both calls finish: neither the handoff nor the receive is lost.
//
//tla:eventually
func Done() bool { return handedOff && received }
