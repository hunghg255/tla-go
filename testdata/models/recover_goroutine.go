// want: pass 3
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

// A panic that a goroutine recovers from does not crash the program.

var (
	c    = make(chan int, 1)
	lost int
)

func worker(c chan int) {
	defer func() {
		if recover() != nil {
			lost++
		}
	}()
	v := <-c
	if v < 0 {
		panic("negative")
	}
}

//tla:max_calls 1
func Put() {
	go worker(c)
	c <- -1
}

func AtMostOne() bool { return lost <= 1 }
