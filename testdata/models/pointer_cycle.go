// want: invariant Straight
// tlc: skip (pointers are not translated to TLA+)
package m

// A ring: printing it stops where it comes back to itself.

type Node struct {
	V    int
	Next *Node
}

var ring = &Node{V: 1, Next: &Node{V: 2}}

func Close() { ring.Next.Next = ring }

func Straight() bool { return ring.Next.Next == nil }
