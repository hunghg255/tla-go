// want: invariant Consistent
package m

import "github.com/hunghg255/tla-go/tla"

type Who string

const (
	Alice Who = "alice"
	Bob   Who = "bob"
)

var balances = map[Who]int{Alice: 1, Bob: 1}
var transfers = 0

// Transfer checks the balance, waits (a network call), then moves money:
// the check is stale by the time the money moves.
func Transfer(from, to Who) {
	if from == to || transfers >= 2 {
		return
	}
	transfers++
	amount := 1
	if balances[from] >= amount {
		note := balances[from] - amount
		tla.Yield()
		balances[from] = note
		if note < 0 {
			return
		}
		tla.Yield()
		balances[to] += amount
	} else {
		tla.Yield()
	}
}

func Consistent() bool {
	return balances[Alice]+balances[Bob] <= 2
}
