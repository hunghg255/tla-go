// want: pass 3
package m

import "github.com/hunghg255/tla-go/tla"

var started = false
var finished = false

//tla:fair
func Job() {
	if started {
		return
	}
	started = true
	tla.Yield()
	finished = true
}

//tla:eventually
func Finishes() bool { return finished }
