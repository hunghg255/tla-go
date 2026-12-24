// want: invariant NotCounted
// tlc: skip (errors are not translated to TLA+)
package m

import "errors"

// Errors are keys by identity, not by message.

var (
	errA, errB = errors.New("timeout"), errors.New("timeout")
	seen       = map[error]int{}
)

func FailA() {
	if seen[errA] < 2 {
		seen[errA]++
	}
}

func FailB() {
	if seen[errB] < 1 {
		seen[errB]++
	}
}

func NotCounted() bool { return !(len(seen) == 2 && seen[errA] == 2 && seen[errB] == 1) }
