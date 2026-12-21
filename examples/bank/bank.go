// Money moves between two accounts. The guard forgets that amount may be
// negative, so a "transfer" of -3 steals from the target.
package bank

type Account string

const (
	Alice Account = "alice"
	Bob   Account = "bob"
)

var balances = map[Account]int{Alice: 2, Bob: 2}

func Transfer(source, target Account, amount int) {
	if balances[source] < amount {
		return
	}
	balances[source] -= amount
	balances[target] += amount
}

func NoOverdraft() bool {
	return balances[Alice] >= 0 && balances[Bob] >= 0
}
