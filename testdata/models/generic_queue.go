// want: pass 22
package m

import "cmp"

// Queue is a bounded queue of anything.
type Queue[T any] struct{ items []T }

func (q *Queue[T]) Push(x T) { q.items = append(q.items, x) }
func (q Queue[T]) Len() int  { return len(q.items) }

func contains[T comparable](xs []T, x T) bool {
	for _, y := range xs {
		if x == y {
			return true
		}
	}
	return false
}

func larger[T cmp.Ordered](a, b T) T {
	if a > b {
		return a
	}
	return b
}

func zero[T any]() T {
	var z T
	return z
}

var jobs Queue[int]
var names Queue[string]
var high int

//tla:values n 1, 2, 3
func Add(n int) {
	if contains(jobs.items, n) || contains[string](names.items, "stop") {
		return
	}
	jobs.Push(n)
	high = larger(high, n)
}

func Stop() {
	if jobs.Len() == 3 && names.Len() == 0 {
		names.Push(zero[string]() + "stop")
	}
}

func HighIsHighest() bool {
	for _, j := range jobs.items {
		if j > high {
			return false
		}
	}
	return high >= zero[int]()
}
