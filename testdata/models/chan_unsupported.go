// want: unsupported
// tlc: skip (channels and goroutines are not translated to TLA+)
package m

import "time"

var n = 0

// time.AfterFunc runs its function on a goroutine of the runtime's own.
func Start() { time.AfterFunc(time.Second, func() { n++ }) }
