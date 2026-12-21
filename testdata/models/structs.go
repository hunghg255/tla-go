// want: invariant Conserved
package m

type Account struct {
	Owner   string
	Balance int
}

var accounts = []Account{{"alice", 2}, {"bob", 2}}

//tla:values amount 1, 2, 3
func Move(from, to int, amount int) {
	if from < 0 || from > 1 || to < 0 || to > 1 || from == to {
		return
	}
	if accounts[from].Balance < amount {
		return
	}
	accounts[from].Balance -= amount
	accounts[to].Balance += amount * 2 // bug: money from nowhere
}

func Conserved() bool {
	return accounts[0].Balance+accounts[1].Balance == 4
}
