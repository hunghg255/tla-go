// want: invariant NotBoth
// tlc: skip (pointers are not translated to TLA+)
package m

// Two connections that look the same are two keys, and each one still finds
// its own entry in a later step, on its own or inside a struct.

type Conn struct{ Bytes int }

type Route struct {
	Conn *Conn
	Port int
}

var (
	a, b   = &Conn{}, &Conn{}
	open   = map[*Conn]int{}
	routes = map[Route]bool{}
	both   bool
)

func Open() {
	if len(open) == 0 {
		open[a], open[b] = 1, 2
		routes[Route{a, 80}] = true
	}
}

func Read() {
	if len(open) == 2 && a.Bytes == 0 {
		a.Bytes = 5
	}
}

func Check() {
	both = open[a] == 1 && open[b] == 2 && a.Bytes == 5 &&
		routes[Route{a, 80}] && !routes[Route{b, 80}]
}

func NotBoth() bool { return !both }
