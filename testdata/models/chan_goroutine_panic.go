// want: panic
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

// A panic in a goroutine crashes the program: it is never a refusal.

var c = make(chan int, 1)

func check(c chan int) {
	v := <-c
	if v < 0 {
		panic("negative")
	}
}

//tla:values n -1, 1
//tla:max_calls 1
func Put(n int) {
	go check(c)
	c <- n
}
