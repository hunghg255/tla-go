// want: runtime
package m

var items = []int{1, 2}
var cursor = 0

func Next() {
	if cursor > 2 {
		return
	}
	cursor++
}

func Current() bool {
	return items[cursor] > 0
}
