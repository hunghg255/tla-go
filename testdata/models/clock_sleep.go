// want: deadlock
// flags: --check-deadlock
// tlc: skip (package time is not translated to TLA+)
package m

import "time"

// A sleep longer than the clock can reach: the call never wakes, which
// --check-deadlock reports with a note about the clock's limit.

var n int

//tla:max_calls 1
func S() {
	time.Sleep(10 * time.Second)
	n = 1
}
