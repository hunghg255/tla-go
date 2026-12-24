// want: unsupported
// tlc: skip (recover is not translated to TLA+)
package m

import "runtime"

// The runtime's own error types are not modelled, only their text.

var known bool

func Ask() {
	defer func() {
		_, known = recover().(*runtime.TypeAssertionError)
	}()
	var x any = 1
	_ = x.(string)
}
