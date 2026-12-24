// want: temporal
// tlc: skip (goroutines and channels)
package m

//tla:fair
func send[T any](c chan T, x T) { c <- x }

// Only the sender is fair: the receiver may never take the value.
func receive[T any](c chan T, to func(T)) {
	x := <-c
	to(x)
}

var c chan string
var got string

func Start() {
	if c == nil {
		c = make(chan string)
		go send(c, "x")
		go receive(c, func(s string) { got = s })
	}
}

//tla:leads_to arrived
func Started() bool { return c != nil }

func arrived() bool { return got == "x" }
