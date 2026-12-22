// want: pass 3
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

// A select with a default never blocks; a nil channel is never ready.

var c chan int // nil
var tries = 0

//tla:max_calls 2
func Poll() {
	select {
	case <-c:
		panic("a nil channel is never ready")
	case c <- 1:
		panic("a nil channel is never ready")
	default:
		tries++
	}
}

func Ok() bool { return tries <= 2 }
