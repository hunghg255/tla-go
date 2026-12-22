// want: runtime
// tlc: skip (a mutex in a struct is not translated to TLA+)
package m

import "sync"

type Box struct{ *sync.Mutex }

var box Box

func Use() { box.Lock() }
