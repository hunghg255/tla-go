// want: invariant Empty
// tlc: skip (a local variable that shares a map)
package m

var all = map[int]bool{}

func Add() {
	local := all
	local[1] = true
}

func Empty() bool { return len(all) == 0 }
