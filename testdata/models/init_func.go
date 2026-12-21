// want: invariant Small
// tlc: skip (func init is not translated)
// func init runs after the initializers, as in Go.
package initfunc

var x int

func init() { x = 5 }

func Inc() {
	if x < 6 {
		x++
	}
}

func Small() bool { return x < 3 }
