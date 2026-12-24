# Concurrency and the real code

Most real bugs aren't in one function. They happen when two requests run
at the same time, or when a call fails halfway through. This page shows how
tla-go finds those bugs, and how it checks each counterexample on your
real, compiled code.

## Two requests at once

Two requests each read a counter, wait, then write it back plus one:

```go
package lostupdate

import "github.com/hunghg255/tla-go/tla"

var count, started, finished int

func Increment() {
	if started == 2 {
		return
	}
	started++
	seen := count
	tla.Yield() // another request can run here
	count = seen + 1
	finished++
}

func CountsEveryIncrement() bool {
	return count == finished
}
```

```text
$ tla-go examples/lostupdate/lostupdate.go
Error: Invariant CountsEveryIncrement is violated.
...
State 3: <Increment() [task 2]>
  count = 0
  started = 2
  finished = 0
  (Increment() [task 1] paused at line 14)
  (Increment() [task 2] paused at line 14)

State 4: <Increment() resumes [task 1]>
  count = 1
  started = 2
  finished = 1
  (Increment() [task 2] paused at line 14)

State 5: <Increment() resumes [task 2]>
  count = 1
  started = 2
  finished = 2
...
Replay it: tla-go examples/lostupdate/lostupdate.go --replay 'Increment(); Increment(); resume 1; resume 2'
Replayed on the compiled Go code: it reaches the same states.
```

Both requests read `0` before either writes, so one increment is lost.

How tla-go runs concurrent calls:

- Each action call is a request. A call runs until it returns or reaches
  `tla.Yield()`, where it pauses as a *task*. tla-go runs up to two calls
  at once by default; `--max-tasks` changes that.
- At every pause, tla-go tries letting every other call start or resume
  first, and keeps the task's locals, loop positions and deferred calls.
- In the trace, `[task 1]` and `[task 2]` tell the calls apart, `resumes`
  means a call carried on after a pause, and the lines in parentheses list
  the calls in flight and where each is paused.

Put `tla.Yield()` where the real code gives up control: an I/O call, a
network round trip, a channel receive, the point between two database
statements. `tla.Yield` may only stand as a statement of the action itself
(not inside a helper or a rule).

## Fix it with a mutex

A package-level `sync.Mutex` works as it does in Go: `Lock` blocks while
another call holds it, `Unlock` releases it, `TryLock` reports whether it
got it. Hold it across the read and the write, and the check passes:

```go
var mu sync.Mutex

func Increment() {
	if started == 2 {
		return
	}
	started++
	mu.Lock()
	seen := count
	tla.Yield()
	count = seen + 1
	mu.Unlock()
	finished++
}
```

`defer mu.Unlock()` works too. A call blocked on `Lock` is shown as
`waiting for a mutex`. With `--check-deadlock`, two calls that wait on each
other's mutexes are a deadlock (exit 11).

### sync.RWMutex

`sync.RWMutex` runs as package sync runs it. Readers (`RLock`, `RUnlock`)
share the lock; a writer (`Lock`, `Unlock`) has it alone. `TryLock` and
`TryRLock` work too. Go prefers the writer: once a writer waits, a new
`RLock` waits behind it, even while only readers hold the lock. So a call
that takes `RLock` twice (directly, or through a helper that locks) can
deadlock with a writer that comes in between.
[rw_recursive.go](../testdata/models/rw_recursive.go) finds it:

```text
State 4: <Report() resumes [task 1]>
  mu = rwmutex(1 reader, a writer waiting, 1 reader waiting)
  (Report() [task 1] blocked in RWMutex.RLock at line 23)
  (Bump() [task 2] blocked in RWMutex.Lock at line 31)
```

A lock prints as `unlocked`, `write-locked`, `rwmutex(2 readers)`, or
`rwmutex(1 reader, a writer waiting)`. `RUnlock` or `Unlock` of a lock
that is not held is a fatal error (exit 12, `runtime`). `RLock` and
`Lock` block only as statements of an action or of a goroutine. In a
helper function they work when they don't have to wait. `&mu` and
`*sync.RWMutex` parameters name the same lock. `RLocker` is
not supported yet.

The replay runs traces with an `RWMutex` on the compiled code, unless a
call in the trace is blocked.

### Locks in structs

A lock can be a field (`c.mu.Lock()`) or embedded, by value or as a
pointer, at any depth (`c.Lock()` on a `struct{ sync.Mutex; ... }`). The
same holds for `sync.RWMutex` and `sync.WaitGroup`.

Copying a struct copies its lock, as in Go: the copy is a separate lock.
A method with a value receiver therefore locks a copy and keeps no one
out. [embed_copied_lock.go](../testdata/models/embed_copied_lock.go) finds
that bug. The check stops with `unsupported` when it would have to compare
structs that hold a lock, use one as a map key, use a copy of an `RWMutex`
or `WaitGroup` made while a call was blocked on it, or assign over a lock
that a call is blocked on.

## A bounded number of requests

`//tla:max_calls N` lets an action start at most N times, so you don't
need a `started` counter in the state:

```go
//tla:max_calls 2
func Increment() {
	seen := count
	tla.Yield()
	count = seen + 1
	finished++
}
```

Only a call that is a step counts. The trace shows
`(Increment() started 2 of 2 times)`.

## Replay: every counterexample, on the compiled code

tla-go runs your model in its own interpreter, so after each safety
violation (a rule, a step rule, a crash or a deadlock) it double-checks the
trace on the real thing. It builds your model's files as a program, with a
small `main` that:

1. sets `//tla:any` variables to the trace's first state;
2. makes each call of the trace, in a goroutine of its own, and stops that
   goroutine at `tla.Yield()` exactly where the trace pauses it (through a
   scheduler hook in the `tla` package);
3. after each step, prints every package-level variable;
4. at the end, makes the failing call, or evaluates the broken rule.

tla-go compares every state with the trace. If they agree, it prints
`Replayed on the compiled Go code: it reaches the same states.` If they
don't, that is a bug in tla-go: it says where they part and exits 4.

The replay needs the `go` command. It is skipped, with the reason, when
`go` is missing, when the model does not build as a program, or when a call
in the trace waits on a mutex (a blocked goroutine can't be paused at a
chosen point). `--no-replay` turns it off.

## Run one schedule: `--replay`

Every safety violation ends with a `Replay it:` line. Its schedule is the
trace written as calls:

```text
init 0; Transfer("alice", "bob", -3); resume 1
```

- `init K` picks the K-th initial state (left out when there is only one);
- a call starts an action with those arguments (any Go constants, even
  outside the values the check tries);
- `resume N` resumes `[task N]`;
- `tick` lets time pass one clock step ([Logical time](time.md)).

`tla-go model.go --replay '<schedule>'` runs just those steps, checks the
rules after each, prints the trace, and replays it on the compiled code.
Fix the code, then run the same schedule to confirm the fix: a step the
fixed code no longer takes (it changes nothing, or is refused, or its task
is gone) is skipped and noted, and the run passes when no rule breaks.

```text
$ tla-go examples/bank/bank.go --replay 'Transfer("alice", "bob", 9); Transfer("alice", "bob", 1)'
The schedule ran to its end. No error has been found.
...
Step 1 of the schedule (Transfer("alice", "bob", 9)) is skipped: it changes nothing.
```

## Crash mode: report any panic

Sometimes you don't have a rule yet; you want to know whether the code can
crash. A Go runtime error always fails the check. `--crashes` (the same as
`--strict-panics`) also reports the panics your own code raises, even with
no rules. Some panics are part of the design; declare them with the error
they carry:

```go
var ErrInsufficient = errors.New("insufficient funds")

//tla:expected ErrInsufficient
func Withdraw(amount int) {
	if amount > balance {
		panic(ErrInsufficient)
	}
	balance -= amount
}
```

or on the command line: `tla-go model.go --crashes --expect ErrInsufficient`.
A panic matches when `errors.Is(value, ErrInsufficient)`, so
`panic(fmt.Errorf("withdraw: %w", ErrInsufficient))` matches too. A panic
that the code recovers from is not reported. A runtime error stays one when
a deferred call only panics again with another value.

## Not supported yet

- `sync.Cond`: use channels or a `sync.WaitGroup`
  ([Channels and goroutines](channels.md)), or make each concurrent call
  an action and mark its pauses with `tla.Yield`.
- Fault injection (tla-py's `tla.environment`, `--max-faults`): model a
  failure as an action or as a parameter that chooses the outcome.
- `context` and `time.AfterFunc`. Timers, `time.Now` and `time.Sleep` run
  on a logical clock ([Logical time](time.md), [timers](channels.md#timers)).
- Checking code in other packages of your module: copy the function into
  the model, or write the model in the package itself.

See [Parity](parity.md) for the plan.
