// want: unsupported
// tlc: skip (package time is not translated to TLA+)
package m

import "time"

var at time.Time

func Later() { at = time.Now().AddDate(0, 0, 1) }
