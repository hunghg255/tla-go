// want: unsupported
// tlc: skip (floats are not translated to TLA+)
package m

// Go adds a new entry for every NaN; tla-go says it can't instead of
// merging them.

var (
	zero = 0.0
	m    = map[float64]int{}
)

func Add() {
	if len(m) < 2 {
		m[zero/zero] = 1
	}
}

func R() bool { return len(m) < 2 }
