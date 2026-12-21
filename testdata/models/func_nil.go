// want: runtime
// tlc: skip (function values are not translated to TLA+)
package m

var hook func()
var n int

func Step() {
	if n < 2 {
		n++
		return
	}
	hook()
}
