// want: pass 2
package m

// Go evaluates the index on the left before it assigns i.

var a = [3]int{0, 0, 0}
var i = 1

func Step() {
	if i != 1 {
		return
	}
	i, a[i] = 2, 9
}

func OldIndex() bool { return a[2] == 0 && (i == 1 || a[1] == 9) }
