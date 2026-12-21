// want: temporal
// tlc: skip (package time is not translated to TLA+)
package m

import "time"

// Without --fair-clock nothing makes time pass: the behavior that stays at
// the start forever never fires.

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
