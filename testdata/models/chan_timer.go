// want: pass 243
// flags: --max-clock-steps 4
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

// Go 1.23 timers: after Stop or Reset no stale value is received, and
// Stop reports whether the timer was still to fire.

import "time"

var start = time.Now()
var t = time.NewTimer(2 * time.Second)
var fired []time.Time
var stopped, resets = 0, 0

//tla:max_calls 1
func Stop() {
	if t.Stop() {
		stopped++
	}
}

//tla:max_calls 1
func Reset() {
	t.Reset(time.Second)
	resets++
}

//tla:max_calls 2
func Wait() {
	v := <-t.C
	fired = append(fired, v)
}

// Each fire is a start, by NewTimer or Reset.
func Fires() bool { return len(fired) <= 1+resets }

// Stopped before it fired, with no Reset after: it never fires.
func StopWorks() bool { return !(stopped == 1 && resets == 0) || len(fired) == 0 }

func NotEarly() bool {
	for _, v := range fired {
		if v.Sub(start) < time.Second {
			return false
		}
	}
	return true
}
