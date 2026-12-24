// want: invariant Unfinished
// tlc: skip (recover is not translated to TLA+)

// What recover returns, and where. The rule breaks once Run is done, so that
// the replay compares every text with the compiled code's.
package m

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
)

type T struct {
	X  int
	mu sync.Mutex
}

func (t T) V() int { return t.X }
func (t *T) Rec()  { l := "Rec:" + text(recover()); log = append(log, l) }

type I interface{ V() int }
type J interface{ Foo() }
type R interface{ Rec() }
type E struct{ s string }

func (e E) Error() string { log = append(log, "Error() ran"); return "E" + e.s }

type G[X any] struct{}

func (g G[X]) Rec() { l := "GRec:" + text(recover()); log = append(log, l) }

var log []string
var errBase = errors.New("base")
var kept any
var n int
var m map[string]int
var arr = []int{1, 2, 3}
var tt T

func text(r any) string {
	if r == nil {
		return "nil"
	}
	_, isErr := r.(error)
	_, isRt := r.(runtime.Error)
	_, isS := r.(string)
	return fmt.Sprint(r, isErr, isRt, isS)
}
func try(name string, f func()) {
	defer func() { l := name + ":" + text(recover()); log = append(log, l) }()
	f()
	log = append(log, name+" fine")
}
func helper() any { return recover() }
func named(p bool) (x int, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("got %v", r)
			x++
		}
	}()
	x = 5
	if p {
		panic("p")
	}
	return 7, nil
}
func unnamed(k int) (int, string) {
	defer func() { recover() }()
	if k == 1 {
		panic(1)
	}
	defer func() {
		if k == 2 {
			panic(2)
		}
	}()
	return 9, "z"
}
func order() (s string) {
	defer func() { s += text(recover()) }()
	defer func() { s += "b" }()
	defer func() { panic("second") }()
	defer func() { s += "a" + text(helper()) }()
	defer func() { func() { s += text(recover()) }() }()
	panic("first")
}
func nested() (s string) {
	defer func() { s += "|out " + text(recover()) }()
	defer func() {
		defer func() { s += "|in " + text(recover()) }()
		panic("inner")
	}()
	panic("outer")
}
func nested2() (s string) {
	defer func() { s += "|out " + text(recover()) }()
	defer func() {
		defer func() { s += "|in " + text(recover()) }()
	}()
	panic("outer")
}
func twice() (s string) {
	defer func() { s += text(recover()) + text(recover()) }()
	panic(E{"t"})
}
func loop() (c int) {
	for i := 0; i < 3; i++ {
		func() {
			defer func() {
				if recover() != nil {
					c += 10
				}
			}()
			if i == 1 {
				panic(i)
			}
			c++
		}()
	}
	return
}
func lock() { tt.mu.Lock(); defer tt.mu.Unlock(); panic("locked") }
func rethrow(f func()) {
	defer func() {
		if r := recover(); r != nil {
			log = append(log, "re")
			panic(r)
		}
	}()
	f()
}

func Run() {
	if log != nil {
		return
	}
	var np *T
	var ni I
	var a any = "s"
	var z int
	neg := -1
	five := 5
	var nf func()
	try("idx", func() { _ = arr[five] })
	try("neg", func() { _ = arr[neg] })
	try("sl1", func() { _ = arr[five:] })
	try("sl2", func() { _ = arr[:five] })
	try("sl3", func() { _ = arr[2:z] })
	try("sl4", func() { _ = arr[neg:] })
	try("sl5", func() { _ = arr[:neg] })
	try("sl6", func() { _ = arr[0:1:five] })
	try("sl7", func() { _ = arr[0:five:3] })
	try("sl8", func() { _ = arr[2:z:3] })
	try("sl9", func() { _ = arr[neg:2:3] })
	try("sl10", func() { _ = arr[:neg:3] })
	try("str", func() { _ = "abc"[five] })
	try("str2", func() { _ = "abc"[five:] })
	try("str3", func() { _ = "abc"[:five] })
	try("div", func() { n = 1 / z })
	try("shift", func() { n = 1 << neg })
	try("map", func() { m["a"] = 1 })
	try("nil", func() { n = np.X })
	try("nili", func() { n = ni.V() })
	try("nilf", func() { nf() })
	try("valp", func() { n = np.V() })
	try("as1", func() { _ = a.(int) })
	try("as2", func() { _ = a.(I) })
	try("as3", func() { _ = ni.(J) })
	try("as4", func() { var x any; _ = x.(int) })
	try("as5", func() { var x any = &tt; _ = x.(T) })
	try("as6", func() { type T struct{}; var x any = T{}; _ = x.(I) })
	try("as7", func() { var x any = E{}; type E struct{}; _ = x.(E) })
	try("cmp", func() { var x, y any = arr, arr; _ = x == y })
	try("hash", func() { mm := map[any]int{}; mm[arr] = 1 })
	try("mk", func() { _ = make([]int, neg) })
	try("mk2", func() { _ = make([]int, five, z) })
	try("rep", func() { _ = strings.Repeat("a", neg) })
	try("max", func() { _ = slices.Max([]int{}) })
	try("pnil", func() { panic(nil) })
	try("pe", func() { panic(errBase) })
	try("pE", func() { panic(E{"x"}) })
	try("pint", func() { panic(int8(3)) })
	try("dp", func() { defer panic("deferred"); panic("x") })
	try("ok", func() {})
	x, err := named(true)
	log = append(log, fmt.Sprint(x, err))
	x, err = named(false)
	log = append(log, fmt.Sprint(x, err))
	for k := 0; k < 3; k++ {
		a, b := unnamed(k)
		log = append(log, fmt.Sprint(a, b))
	}
	o, p, q, w, c := order(), nested(), nested2(), twice(), loop()
	log = append(log, o, p, q, w, fmt.Sprint(c))
	try("lock", lock)
	try("re", func() { rethrow(func() { panic(errBase) }) })
	try("re2", func() { rethrow(func() { _ = arr[five] }) })
	func() { defer (&tt).Rec(); panic("m") }()
	func() { var r R = &tt; defer r.Rec(); panic("i") }()
	func() { f := (&tt).Rec; defer f(); panic("mv") }()
	func() { defer G[int]{}.Rec(); panic("g") }()
	func() { var r R = G[string]{}; defer r.Rec(); panic("gi") }()
	func() { defer func() { kept = recover() }(); _ = arr[five] }()
	l := text(recover())
	log = append(log, l)
	func() {
		defer func() { r := recover(); log = append(log, fmt.Sprint(errors.Is(r.(error), errBase))) }()
		panic(fmt.Errorf("w: %w", errBase))
	}()
	func() { n = 100; defer func() { recover() }(); n, arr[five] = 1, 2 }()
	log = append(log, fmt.Sprint(n))
	func() { n = 100; defer func() { recover() }(); arr[five], n = 1, 2 }()
	log = append(log, fmt.Sprint(n))
}
func Unfinished() bool { return log == nil }
