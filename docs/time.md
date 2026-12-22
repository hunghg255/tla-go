# Logical time

Code that reads the clock (leases, timeouts, circuit breakers, rate
limiters) can be checked as it is written: `time.Now()`, `t.Before(u)`,
`t.Add(d)`, `time.Since`, `time.Sleep`. A model that calls `time.Now`, `Since`,
`Until` or `Sleep` gets a logical clock in its state. The clock moves only when tla-go moves
it, so a deadline passes at a moment the checker picks, and it tries that
moment between any two steps.

```go
package lease

import "time"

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

// Checks the lease, sleeps, then writes without checking again.
//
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
```

```text
$ tla-go --clock-step 500ms --max-clock-steps 6 lease.go
Checking lease.go: 3 state variables, 2 actions, 1 invariants and checks, 0 properties, 1 initial states.
The clock starts at 2026-01-01T00:00:00Z (start); time passes in steps of 500ms, at most 6 times (--clock-step, --max-clock-steps).
Error: Invariant WritesHoldTheLease is violated.
...
State 6: <time passes to start+1.5s>
  holder = "a"
  expires = start+2s
  writes = nil
  time = start+1.5s
  (Work("a") [task 1] in time.Sleep until start+1.5s, at line 30)
  (Work() started 1 of 1 times)

State 7: <Work("a") resumes [task 1]>
...
Replay it: tla-go lease.go --replay 'Acquire("a"); Work("a"); tick; tick; tick; resume 1; tick'
Replayed on the compiled Go code: it reaches the same states.
```

## How the clock moves

- The clock starts at 2026-01-01 00:00 UTC (as in tla-py). A trace shows
  times as their distance from it (`start+1.5s`), the zero time as
  `time.Time{}`, and the clock itself as `time = ...` in each state.
- Code takes no time to run. Time moves only in a **time passes** step,
  which moves the clock `--clock-step` (default 1s). It can happen in any
  state, between any two steps, and while calls are paused at `tla.Yield`.
- Time passes at most `--max-clock-steps` times in a behavior (default 3;
  0: never), so the state space stays finite. A pass holds only for that
  much time: pick a step and a count that reach past the model's longest
  timeout. Durations that are multiples of the step see both sides of
  every deadline: the step at the deadline and the step after it.
- `time.Sleep(d)` in an action's own body pauses the call, as `tla.Yield`
  does, and the call can go on once the clock reaches its wake time. With
  `d <= 0` it returns at once, as in Go. A sleep longer than the clock can
  reach never ends: with `--check-deadlock` that is a deadlock, and the
  output says it may be only the clock's limit.
- **Time passing is not fair** unless you say so. Without it, a behavior
  may stay at one moment forever, so `//tla:eventually` properties that
  wait on a deadline fail. `--fair-clock` makes time passing weakly fair:
  a behavior does not stop while time can still pass. The bound still
  holds: after `--max-clock-steps` steps time stops for good.
- Rules may read the clock: `time.Now()` in a rule is the state's time, and
  `tla.Old(time.Now())` in a `//tla:always` rule is the time before the
  step.

## What runs on the clock

| Function | |
| --- | --- |
| `time.Now`, `time.Since`, `time.Until` | the logical clock |
| `time.Sleep` | a pause until the clock reaches the wake time (an action's own statement only) |
| `Time` methods | `Add`, `Sub`, `Before`, `After`, `Equal`, `Compare`, `IsZero`, `Unix`, `UnixMilli`, `UnixNano`, `Truncate`, `Round`, `String` |
| `Duration` methods | `Seconds`, `Minutes`, `Hours`, `Milliseconds`, `Microseconds`, `Nanoseconds`, `String`, `Truncate`, `Round`, `Abs` |
| Values | `time.Time` in variables, fields, slices and maps; `time.Duration` and its constants (`time.Second`) |

The methods are the time package's own, run on the clock's times, so they
give exactly what the compiled code gives. A `Duration` is an integer of
nanoseconds and prints as one (`2000000000`).

Timers (`time.After`, `NewTimer`, `NewTicker`, `Tick`, `Stop`, `Reset`)
run on the same clock: see [Timers](channels.md#timers).

Not yet: `time.AfterFunc`, `context.WithTimeout`, `time.Unix` and
`time.Date` (they depend on the local time zone), `AddDate`, `Format` and
`Parse`, `Local` and `In`. Each stops the check and names the line. The TLA+
translator takes durations, which are ints, but not the clock or
`time.Time`: `--engine tlc` names the first use.

## The replay

The replay runs the compiled code on the same clock. In its copy of the
model, calls of `time.Now`, `Since`, `Until` and `Sleep` go to a clock that
starts at the same moment and moves where the trace lets time pass; a
`Sleep` pauses its goroutine until the trace resumes the call. Everything
else is the real time package. In a schedule, `tick` is one time passes
step:

```bash
tla-go lease.go --clock-step 500ms --max-clock-steps 6 --replay 'Acquire("a"); Work("a"); tick; tick; tick; resume 1'
```

[real_gobreaker.go](../testdata/models/real_gobreaker.go) checks
`github.com/sony/gobreaker` copied verbatim, `time.Now` and all.
