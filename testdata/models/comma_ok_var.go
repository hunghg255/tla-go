// want: pass 3
package m

var seen = map[int]bool{}

var last, found bool

func See() { seen[1] = true }

func Look() {
	v, ok := seen[1]
	last, found = v, ok
}

func Agree() bool {
	var v, ok = seen[1]
	return v == ok && last == found
}
