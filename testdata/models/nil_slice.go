// want: pass 3
package m

// nil assigned to a slice is the empty slice: append works on it, and it is
// the same state as a slice emptied any other way.

var xs []int

func Add() {
	xs = append(xs, 1)
	if len(xs) > 2 {
		xs = nil
	}
}
