// want: pass 2
package m

import "github.com/hunghg255/tla-go/tla"

var count = 0

func Increment() { count++ }

//tla:constraint
func Small() bool { return count < 2 }

func NotNegative() bool {
	tla.Assume(true)
	return count >= 0
}
