// want: invariant Small
// tlc: skip (function values are not translated to TLA+)
package m

import "github.com/hunghg255/tla-go/tla"

// A closure kept in a variable captures a local of a call that is paused:
// both change the same variable, across steps.

var g func() int
var seen int

func Share() {
	if g != nil {
		return
	}
	x := 0
	g = func() int { x++; return x }
	tla.Yield()
	x += 10
	seen = x
}

func CallG() {
	if g != nil && seen < 20 {
		seen = g()
	}
}

func Small() bool { return seen < 13 }
