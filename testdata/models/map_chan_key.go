// want: unsupported
// tlc: skip (channels are not translated to TLA+)
package m

type Sub struct{ C chan int }

var (
	a, b = make(chan int), make(chan int)
	subs = map[Sub]bool{}
)

func Add() { subs[Sub{a}], subs[Sub{b}] = true, true }

func One() bool { return len(subs) < 2 }
