// want: invariant CountsEveryIncrement
// Each request arrives at most twice; the second read races the first write.
package maxcalls

import "github.com/hunghg255/tla-go/tla"

var count, finished int

//tla:max_calls 2
func Increment() {
	seen := count
	tla.Yield()
	count = seen + 1
	finished++
}

func CountsEveryIncrement() bool {
	return count == finished
}
