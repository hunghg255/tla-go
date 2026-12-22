// want: pass 6
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

// A goroutine fills a channel and closes it; the action's range loop ends
// when the channel is closed and drained.

var sum = 0
var finished = false

func fill(c chan<- int) {
	defer close(c)
	for i := 1; i <= 3; i++ {
		c <- i
	}
}

//tla:max_calls 1
func Run() {
	c := make(chan int, 1)
	go fill(c)
	for v := range c {
		sum += v
	}
	v, ok := <-c
	if ok || v != 0 {
		panic("a closed channel gives the zero value and false")
	}
	finished = true
}

func Total() bool { return !finished || sum == 6 }
