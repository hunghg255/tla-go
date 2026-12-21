// Two increments read the count, wait, then write it back: one is lost.
package lostupdate

import "github.com/hunghg255/tla-go/tla"

var count, started, finished int

func Increment() {
	if started == 2 {
		return
	}
	started++
	seen := count
	tla.Yield()
	count = seen + 1
	finished++
}

func CountsEveryIncrement() bool {
	return count == finished
}
