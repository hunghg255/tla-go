// want: pass 4
// A capped action and an uncapped one; a call that changes nothing does
// not use up a start.
package maxcallsok

var count int
var open bool

//tla:max_calls 2
func Bump() {
	if !open {
		return
	}
	count++
}

func Open() {
	open = true
}

func Small() bool {
	return count <= 2
}
