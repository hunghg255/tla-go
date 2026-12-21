// want: pass 3
package m

// Durations alone are ints: no clock, and TLC checks the model too
// (in milliseconds: TLC's integers are 32 bits).

import "time"

var d time.Duration

func Add() {
	if d < 2*time.Millisecond {
		d += time.Millisecond
	}
}

func Small() bool { return d < 3*time.Millisecond }
