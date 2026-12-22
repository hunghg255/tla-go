// want: pass 45
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

// A producer and a consumer share a buffered channel. A send to a full
// buffer blocks until a receive makes room; a receive from an empty one
// blocks until a send.

var jobs = make(chan int, 2)
var sent, got = 0, 0

//tla:max_calls 3
func Produce() {
	sent++
	jobs <- sent
}

//tla:max_calls 3
func Consume() {
	v := <-jobs
	got += v
}

func InOrder() bool { return got <= sent*(sent+1)/2 && len(jobs) <= cap(jobs) }
