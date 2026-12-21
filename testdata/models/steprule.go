// want: action NeverDecreases
package m

import "github.com/hunghg255/tla-go/tla"

var count = 0

//tla:values by 1, 2
func Step(by int) {
	if count < 4 {
		count += by
	}
}

func Reset() {
	if count == 5 {
		count = 0
	}
}

//tla:always
func NeverDecreases() bool {
	return count >= tla.Old(count)
}
