// want: invariant Total
// tlc: skip (recover is not translated to TLA+)
package m

// The recover keeps the program up, and hides that the transfer stopped
// half way.

var a, b = 2, 0

func credit(n int) {
	if b+n > 1 {
		panic("over the limit")
	}
	b += n
}

//tla:values n 1, 2
func Transfer(n int) {
	defer func() { recover() }()
	if a < n {
		return
	}
	a -= n
	credit(n)
}

func Total() bool { return a+b == 2 }
