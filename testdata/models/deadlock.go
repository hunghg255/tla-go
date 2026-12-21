// want: deadlock
// flags: --check-deadlock
package m

var fuel = 2

func Drive() {
	if fuel == 0 {
		return
	}
	fuel--
}
