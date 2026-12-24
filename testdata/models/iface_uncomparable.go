// want: runtime
// tlc: skip (interfaces are not translated to TLA+)
package m

// Comparing two interfaces that hold slices panics, as in Go.

var last any = 0

func Set() { last = []int{1} }

func Same(n int) {
	if last == any(n) || last == last {
		last = 0
	}
}

func Known() bool { return last != nil }
