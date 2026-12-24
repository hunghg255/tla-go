// want: invariant Unfinished
// tlc: skip (recover is not translated to TLA+)
package m

import "fmt"

// Go refuses a slice whose bytes no address space holds.

var said []string

func try(n, c int64) {
	defer func() { said = append(said, fmt.Sprint(recover())) }()
	_ = make([]int, n, c)
}

func Run() {
	if said == nil {
		try(1<<60, 1<<60)
		try(1<<46, 1<<46)
		try(1, 1<<46)
		try(1, 1<<62)
	}
}

func Unfinished() bool { return said == nil }
