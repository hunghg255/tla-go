// want: invariant WritesHoldTheLease
// flags: --clock-step 500ms --max-clock-steps 6
// tlc: skip (package time is not translated to TLA+)
package m

import (
	"time"

	"github.com/hunghg255/tla-go/tla"
)

// A lease: the holder renews it, others take it once it has expired.
// The bug: Work checks the lease, sleeps, then writes without checking
// again, so its write can land after the lease went to someone else.

type Owner string

const (
	A Owner = "a"
	B Owner = "b"
)

var holder Owner
var expires time.Time
var writes []Owner

func Acquire(o Owner) {
	now := time.Now()
	if holder == "" || !now.Before(expires) {
		holder, expires = o, now.Add(2*time.Second)
	}
}

//tla:max_calls 1
func Work(o Owner) {
	if holder != o || time.Until(expires) <= 0 {
		return
	}
	time.Sleep(1500 * time.Millisecond)
	writes = append(writes, o)
}

// Every write is by the holder of a live lease.
func WritesHoldTheLease() bool {
	return len(writes) == 0 || (writes[len(writes)-1] == holder && time.Now().Before(expires))
}

// The clock never goes back.
//
//tla:always
func ClockMoves() bool {
	return !time.Now().Before(tla.Old(time.Now()))
}
