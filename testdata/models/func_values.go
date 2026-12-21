// want: invariant Small
// tlc: skip (function values are not translated to TLA+)
package m

// Function values: closures that share a variable, method values,
// function-typed fields, loop variables per iteration, a recursive closure
// and a deferred closure that changes a named result.

type Counter struct{ N int }

func (c *Counter) Inc()    { c.N++ }
func (c Counter) Get() int { return c.N }

func double(x int) int { return 2 * x }

type Hooks struct {
	Map      func(int) int
	OnChange func(from, to int)
}

var hooks = Hooks{Map: double}
var counter Counter
var total, changes, loops, frozen int

func makeAdder() (func() int, func() int) {
	n := 0
	return func() int { n++; return n }, func() int { return n }
}

func Step() {
	inc, get := makeAdder()
	inc()
	inc()
	hooks.OnChange = func(from, to int) { changes += to - from }
	before := total
	total = hooks.Map(get()) // 4
	hooks.OnChange(before, total)
	add := counter.Inc
	add()
	get2 := counter.Get // copies the counter now
	counter.N += 10
	frozen = get2()
}

func Loop() {
	var fns []func() int
	for i := 0; i < 3; i++ {
		fns = append(fns, func() int { return i })
	}
	var fib func(int) int
	fib = func(n int) int {
		if n < 2 {
			return n
		}
		return fib(n-1) + fib(n-2)
	}
	loops = fns[0]() + 10*fns[1]() + 100*fns[2]() + 1000*fib(6) + withDefer()
}

func withDefer() (r int) {
	defer func() { r *= 3 }()
	return 2
}

// Fails once both ran: total 4, changes 4, counter 11, frozen 1,
// loops 0 + 10 + 200 + 8000 + 6.
func Small() bool {
	return !(counter.N > 0 && loops > 0) || total+changes+counter.N+frozen+loops < 8236
}
