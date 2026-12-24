// want: pass 9
// tlc: skip (pointers are not translated to TLA+)
package m

import (
	"slices"

	"github.com/hunghg255/tla-go/tla"
)

// A pointer that did not change is the same before and after the step, also
// as a map key, in a slice and inside a struct, whatever it points to.

type Conn struct{ Sent int }

type Slot struct {
	Conn *Conn
	Port int
}

var (
	a, b  = &Conn{}, &Conn{}
	lead  = a
	conns = []*Conn{a, b}
	slot  = Slot{a, 80}
	sent  = map[*Conn]int{a: 0, b: 0}
	done  = make(chan int)
)

func Send(second bool) {
	c := a
	if second {
		c = b
	}
	if c.Sent < 2 {
		c.Sent++
		sent[c]++
	}
}

//tla:always
func Same() bool {
	old := tla.Old(lead)
	return old == lead && !(old != lead) && old != b && tla.Old(b) != lead &&
		tla.Old(slot) == slot && tla.Old(done) == done &&
		slices.Contains(tla.Old(conns), b) && slices.Index(conns, tla.Old(b)) == 1
}

//tla:always
func Counts() bool {
	before := tla.Old(sent)
	total := 0
	for c, n := range sent {
		if n < before[c] || n != c.Sent {
			return false
		}
		total += n - before[c]
	}
	mixed := map[*Conn]bool{a: true, tla.Old(a): true}
	mixed[tla.Old(b)] = true
	delete(mixed, b)
	return total == 1 && len(mixed) == 1 && sent[tla.Old(a)] == a.Sent
}

//tla:always
func OldValue() bool {
	return tla.Old(lead).Sent == tla.Old(lead.Sent) && tla.Old(lead).Sent <= lead.Sent
}
