// want: pass 2
// tlc: skip (functions with side effects in expressions are not translated to TLA+)
package m

// Go evaluates each call once, and the operands on both sides of an
// assignment before it assigns.

var calls = 0
var bad = ""

func bump() int { calls++; return calls }
func pass() int { return bump() }
func id(n int) int {
	return n
}

type node struct {
	next *node
	v    int
}

func check(ok bool, what string) {
	if !ok && bad == "" {
		bad = what
	}
}

func Run() {
	if calls > 0 {
		return
	}
	check(pass() == 1 && calls == 1, "return f()")
	check(id(bump()) == 2 && calls == 2, "g(f())")

	a := []int{0, 0, 0, 0, 0, 0}
	a[bump()]++
	check(a[3] == 1 && calls == 3, "a[f()]++")
	a[bump()] += 5
	check(a[4] == 5 && calls == 4, "a[f()] += 5")
	a[bump()-5] = bump()
	check(a[0] == 6 && calls == 6, "a[f()] = f()")

	i := 1
	i, a[i] = 2, 9
	check(i == 2 && a[1] == 9 && a[2] == 0, "i, a[i] = 2, 9")

	p := &node{v: 1}
	q := &node{v: 2}
	first := p
	p, p.next = q, q
	check(first.next == q && q.next == nil, "p, p.next = q, q")

	m := map[int]int{}
	m[bump()] |= 4
	check(m[7] == 4 && calls == 7, "m[f()] |= 4")
}

func Right() bool { return bad == "" }
