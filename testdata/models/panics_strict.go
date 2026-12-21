// want: panic
// flags: --strict-panics
package m

var balance = 2

//tla:values amount 1, 3
func Withdraw(amount int) {
	if amount > balance {
		panic("insufficient funds")
	}
	balance -= amount
}

func NonNegative() bool { return balance >= 0 }
