// A counter with a rule it breaks after three calls.
package counter

var count = 0

func Increment() {
	count++
}

func Small() bool {
	return count < 3
}
