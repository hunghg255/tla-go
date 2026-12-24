// want: unsupported
// tlc: skip (recover is not translated to TLA+)
package m

// What recover returns for panic(nil) says something else in newer versions
// of Go.

var last error
var failed bool

func Run() {
	defer func() { failed = recover() != nil }()
	panic(last)
}
