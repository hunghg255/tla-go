// want: pass 2
package m

// Close waits for a state that is never reached: the check passes, with a
// warning.

var state int

func Open() {
	if state == 0 {
		state = 1
	}
}

func Close() {
	if state == 2 {
		state = 0
	}
}

func Known() bool { return state <= 2 }
