// want: invariant Apart
// tlc: skip (TLA+ sequences are values: they do not share an array)
package m

// base has room for a fourth element, so both appends write it to the
// same place, although each happens in a step of its own.

var base = append([]int{1, 2}, 3)
var a, b []int

//tla:max_calls 1
func First() { a = append(base, 10) }

//tla:max_calls 1
func Second() { b = append(base, 20) }

func Apart() bool { return a == nil || a[3] == 10 }
