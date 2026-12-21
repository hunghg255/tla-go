// want: invariant AtMostOnce
package m

import (
	"github.com/hunghg255/tla-go/tla"
)

type Key string

const (
	K1 Key = "k1"
	K2 Key = "k2"
)

var claimed = map[Key]bool{}
var processed = map[Key]int{}

// Handle claims a key, but the claim is a read-then-write with a wait in
// between, so two deliveries of one key both process it.
func Handle(k Key) {
	if claimed[k] {
		return
	}
	tla.Yield()
	claimed[k] = true
	processed[k]++
}

func AtMostOnce() bool {
	for _, n := range processed {
		if n > 1 {
			return false
		}
	}
	return true
}
