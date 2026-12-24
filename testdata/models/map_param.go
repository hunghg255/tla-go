// want: pass 3
package m

// A function that changes a map or a slice it gets changes the caller's.

type Set[K comparable] map[K]bool

func (s Set[K]) Add(k K) { s[k] = true }

func put(m map[int]string, k int, v string) { m[k] = v }

func first[T any](xs []T, v T) { xs[0] = v }

var seen = Set[string]{}
var names = map[int]string{}
var marks = []int{0, 0}
var n int

func Step() {
	if n == 2 {
		return
	}
	n++
	seen.Add("a")
	put(names, n, "x")
	first(marks, n)
}

func Changed() bool {
	return marks[0] == n && len(names) == n && (n == 0 || seen["a"])
}
