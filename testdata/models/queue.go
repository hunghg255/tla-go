// want: invariant Bounded
package m

type Item int

const (
	A Item = 1
	B Item = 2
)

var queue []Item

func Push(x Item) {
	if len(queue) > 2 {
		return
	}
	queue = append(queue, x)
}

func Pop() {
	if len(queue) == 0 {
		return
	}
	queue = queue[1:]
}

func Bounded() bool {
	return len(queue) <= 2
}
