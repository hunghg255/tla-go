// want: action LeaderStays
// tlc: skip (pointers are not translated to TLA+)
package m

import "github.com/hunghg255/tla-go/tla"

// The new leader looks the same as the old one, but is another node.

type Node struct{ Term int }

var (
	first, second = &Node{}, &Node{}
	leader        = first
)

func Work() {
	if leader.Term < 1 {
		leader.Term++
	}
}

func Elect() {
	if first.Term == 0 {
		leader = second
	}
}

//tla:always
func LeaderStays() bool { return tla.Old(leader) == leader }
