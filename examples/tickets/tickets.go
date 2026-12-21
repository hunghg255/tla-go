// Two people buy the last ticket at the same time.
package tickets

import "github.com/hunghg255/tla-go/tla"

var tickets = 1
var sold = 0

func Buy() {
	if tickets > 0 {
		tla.Yield() // say, waiting for the payment
		tickets--
		sold++
	}
}

func NeverOversold() bool {
	return sold <= 1
}
