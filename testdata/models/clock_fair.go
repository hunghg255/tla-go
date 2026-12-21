// want: pass 6
// flags: --fair-clock
// tlc: skip (package time is not translated to TLA+)
package m

import "time"

// A timer fires once its deadline has passed. Fire is fair, and with
// --fair-clock time passing is too, so it eventually fires.

var deadline = time.Now().Add(2 * time.Second)
var fired bool

//tla:fair
func Fire() {
	if !fired && !time.Now().Before(deadline) {
		fired = true
	}
}

//tla:eventually
func Fired() bool { return fired }
