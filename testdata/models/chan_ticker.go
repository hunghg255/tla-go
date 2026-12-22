// want: pass 301
// flags: --max-clock-steps 4
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

// A ticker's value is the time it was due; ticks no one received are
// dropped, as in Go.

import "time"

var tk = time.NewTicker(time.Second)
var ticks []time.Time

//tla:max_calls 3
func Wait() {
	v := <-tk.C
	ticks = append(ticks, v)
}

//tla:max_calls 1
func Stop() { tk.Stop() }

// Each tick is received once, though two calls may store theirs in
// either order.
func NoDuplicates() bool {
	for i := range ticks {
		for j := i + 1; j < len(ticks); j++ {
			if ticks[i].Equal(ticks[j]) {
				return false
			}
		}
	}
	return true
}
