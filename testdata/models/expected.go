// want: pass 3
// flags: --strict-panics
// tlc: skip (--strict-panics is native only)
// Withdraw panics with ErrInsufficient by design; //tla:expected says so.
package expected

import "errors"

var ErrInsufficient = errors.New("insufficient funds")

var balance = 2

//tla:expected ErrInsufficient
//tla:values amount 1, 2
func Withdraw(amount int) {
	if amount > balance {
		panic(ErrInsufficient)
	}
	balance -= amount
}

func NotNegative() bool {
	return balance >= 0
}
