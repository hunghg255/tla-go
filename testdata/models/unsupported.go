// want: unsupported
package m

var ch = 0

// A receive inside an expression: tla-go blocks only at statements.
func Send() {
	c := make(chan int, 1)
	c <- 1
	ch += <-c
}
