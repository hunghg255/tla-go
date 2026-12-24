// want: pass 2
// tlc: skip (pointers)
package m

import (
	"slices"
	"sort"
)

// A pointer to an element points to a place in the array. Whatever puts
// another value there, the pointer sees it.

type P struct{ A int }

var got []int

func see(change func(xs []P)) {
	xs := []P{{3}, {1}, {2}}
	first := &xs[0]
	change(xs)
	got = append(got, first.A, xs[0].A)
}

func Run() {
	if got != nil {
		return
	}
	see(func(xs []P) { slices.SortFunc(xs, func(a, b P) int { return a.A - b.A }) })
	see(func(xs []P) { sort.Slice(xs, func(i, j int) bool { return xs[i].A < xs[j].A }) })
	see(func(xs []P) { slices.Reverse(xs) })
	see(func(xs []P) { copy(xs, xs[1:]) })
	see(func(xs []P) { clear(xs) })
	see(func(xs []P) { _ = append(xs[:0], P{9}) })
}

func Right() bool {
	for i, want := range []int{1, 1, 1, 1, 2, 2, 1, 1, 0, 0, 9, 9} {
		if got != nil && got[i] != want {
			return false
		}
	}
	return true
}
