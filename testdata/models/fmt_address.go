// want: unsupported
// tlc: skip (package fmt is not translated to TLA+)
package m

// fmt prints an address here, which differs from run to run.

import "fmt"

type T struct{ n *T }

var s = ""

func Run() { s = fmt.Sprint(T{n: &T{}}) }
