// want: unsupported
package m

var ch = 0

func Send() {
	c := make(chan int, 1)
	c <- 1
	ch++
}
