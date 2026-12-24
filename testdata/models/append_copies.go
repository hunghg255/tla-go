// want: invariant NotYet
// tlc: skip (pointers)
package m

// When append needs a new array, it copies the structs into it: the old
// slice, and a pointer into it, keep theirs.

type P struct{ A int }

var old = []P{{1}}
var grown []P
var first = &old[0]

func Grow() {
	if grown != nil {
		return
	}
	grown = append(old, P{2})
	grown[0].A = 5
	first.A += 7
}

func NotYet() bool { return old[0].A != 8 || grown[0].A != 5 }
