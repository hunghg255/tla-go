// want: pass 5
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

// //tla:fair on a function makes the goroutines that run it fair.

var c = make(chan int, 1)
var got = 0

//tla:fair
func consume(c chan int) {
	for v := range c {
		got += v
	}
}

func init() { go consume(c) }

//tla:fair
//tla:max_calls 1
func Put() { c <- 1 }

//tla:eventually
func Got() bool { return got == 1 }
