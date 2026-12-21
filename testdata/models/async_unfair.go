// want: temporal
package m

import "github.com/hunghg255/tla-go/tla"

var started = false
var finished = false

//tla:fair
func Kick() {
	if started {
		return
	}
	started = true
}

func Job() {
	if !started || finished {
		return
	}
	tla.Yield()
	finished = true
}

//tla:eventually
func Finishes() bool { return finished }
