// want: invariant NotYet
// tlc: skip (package time is not translated to TLA+)
package m

import "time"

// The time and duration functions on the logical clock; the replay checks
// every value against the real time package.

var start = time.Now()
var zero time.Time
var at time.Time
var since, until time.Duration
var secs float64
var text, dtext string
var flags []bool
var cmp int
var unix int64

func Measure() {
	at = time.Now().Add(1500 * time.Millisecond)
	since = time.Since(start)
	until = time.Until(at)
	secs = until.Seconds() + since.Minutes()
	text = at.Truncate(time.Second).String()
	dtext = (90 * time.Second).String() + " " + until.Round(time.Second).String()
	flags = []bool{zero.IsZero(), at.After(start), at.Before(start), at.Equal(at.Add(0)), start.Add(since).Equal(time.Now())}
	cmp = at.Compare(start)
	unix = at.UnixMilli() - start.UnixMilli() + at.Sub(start).Milliseconds()
}

func NotYet() bool { return since == 0 }
