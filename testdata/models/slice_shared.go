// want: invariant Kept
// tlc: skip (TLA+ sequences are values: they do not share an array)
package m

// head keeps sharing the array of all from one step to the next, so an
// append to it overwrites an element of all.

var all = []int{1, 2, 3}
var head []int

func Take() { head = all[:1] }

//tla:max_calls 1
func Add() {
	if head != nil {
		head = append(head, 9)
	}
}

func Kept() bool { return all[1] == 2 }
