// want: runtime
// tlc: skip (interfaces are not translated to TLA+)
package m

type Clock interface{ Now() int }

var clock Clock // never set

var now int

func Tick() { now = clock.Now() }

func Positive() bool { return now >= 0 }
