# Channels, goroutines and timers

tla-go runs channels, `select`, `go` statements, `sync.WaitGroup` and
timers the way Go's runtime does. It also tries every order in which the goroutines can run.
The native engine runs them. The TLA+ translator and the replay do not
(see [below](#what-the-check-does-not-do)).

## A first model

```go
package pool

import "sync"

var mu sync.Mutex
var results []int
var returned = false

func worker(jobs <-chan int) {
	for j := range jobs {
		mu.Lock()
		results = append(results, j)
		mu.Unlock()
	}
}

//tla:max_calls 1
func Run() {
	jobs := make(chan int)
	go worker(jobs)
	go worker(jobs)
	jobs <- 1
	jobs <- 2
	close(jobs)
	returned = true
}

func AllDone() bool { return !returned || len(results) == 2 }
```

This is [chan_pool_bug.go](../testdata/models/chan_pool_bug.go). `Run`
hands out the jobs but does not wait for the workers, so it can return
before they finish:

```text
Error: Invariant AllDone is violated.
Error: The behavior up to this point is:
State 1: <Initial predicate>
  mu = unlocked
  results = nil
  returned = false

State 2: <Run() [task 3]>
  mu = unlocked
  results = nil
  returned = false
  (go worker(chan) [task 1] not started at line 25)
  (go worker(chan) [task 2] not started at line 26)
  (Run() [task 3] blocked in a send at line 27)
  (Run() started 1 of 1 times)

State 3: <go worker(chan) starts [task 1]>
  mu = unlocked
  results = [1]
  returned = false
  (go worker(chan) [task 1] blocked in a receive at line 15)
  (go worker(chan) [task 2] not started at line 26)
  (Run() [task 3] ready to go on after its send at line 27)
  (Run() started 1 of 1 times)

State 4: <Run() resumes [task 3]>
  mu = unlocked
  results = [1]
  returned = true
  (go worker(chan) [task 1] ready to go on after its receive at line 15)
  (go worker(chan) [task 2] not started at line 26)
  (Run() started 1 of 1 times)
Replay it: tla-go testdata/models/chan_pool_bug.go --replay 'Run(); resume 1; resume 3'
```

The fix is to wait for the workers, with a `sync.WaitGroup`
([wg_wait.go](../testdata/models/wg_wait.go)) or a `done` channel that
each worker sends on when it finishes
([chan_pool_done.go](../testdata/models/chan_pool_done.go)). Both pass.

## How steps work

A call runs until it finishes or blocks. This holds for an action, a
resumed call and a goroutine. Another call can run only at that point,
just as at `tla.Yield()`.

- **`go f(x)`** evaluates `f` and `x` at that moment, as Go does. It
  starts a goroutine, which is a task of its own. The task runs from its
  first statement at a later step, `go f(x) starts [task N]`. A goroutine
  can be started in an action, in a goroutine, in a helper function or in
  `func init()`.
- **A send or a receive that can complete does so at once.** A send to a
  receiver that is already waiting hands it the value. A receive from a
  waiting sender takes the sender's value, and with a buffer the sender's
  value moves into the buffer. These are the runtime's rules, in its
  order: the oldest waiter goes first.
- **One that can't complete blocks.** The call stays in the state as
  `blocked in a send`, `blocked in a receive` or `blocked in select`.
  When another step completes it, the call reads `ready to go on after
  its send` (or receive). It goes on at a later step,
  `X() resumes [task N]`. A blocked call never retries on its own.
- **`select`** evaluates every channel and every value to send first,
  once and in source order. If several cases are ready, the check tries
  each one, because Go picks among them at random. If none is ready, the
  `default` runs. With no `default`, the call blocks on all the cases,
  and the first case another step completes wins. `select {}` blocks
  forever.
- **`close(ch)`** wakes every blocked receiver with the zero value and
  `false`, and every blocked sender, which then panics with `send on
  closed channel`. `for v := range ch` ends once the channel is closed
  and empty. `defer close(ch)` works.
- **A nil channel** is never ready. `close` of a nil or closed channel,
  and a send on a closed channel, are runtime errors (exit 12, `runtime`).
- **A panic in a goroutine** crashes the program, as in Go. The check
  always reports it (`A goroutine panicked`), even without
  `--strict-panics`. In an action, a panic still refuses the call. In a
  goroutine there is no caller to refuse. A goroutine that recovers from
  its panic does not crash the program.

A channel prints as its buffer and capacity: `chan[1, 2] (cap 2)`, or
`chan[] (cap 0, closed)`. A goroutine is named by its call, `go
worker(1)`, with channel arguments written `chan`.

## WaitGroup

`sync.WaitGroup` runs as package sync runs it:

- `wg.Add(n)` and `wg.Done()` move the counter. A counter below zero
  panics with `sync: negative WaitGroup counter`, a runtime error.
- `wg.Wait()` returns at once when the counter is zero. Otherwise it
  blocks the call (`blocked in WaitGroup.Wait`). When the counter reaches
  zero, every blocked `Wait` is released together (`ready to go on after
  its WaitGroup.Wait`). If the counter goes up again before a released
  `Wait` returns, Go panics with `sync: WaitGroup is reused before
  previous Wait has returned`, and so does the check.
- `wg.Go(f)` (Go 1.25 and later) is `wg.Add(1)` and a goroutine that
  runs `f` and then calls `wg.Done()`.
- `&wg`, a `*sync.WaitGroup` parameter or field, and a closure that
  captures `wg` all name the same wait group.

`wg.Wait()` blocks only as a statement of an action or of a goroutine,
like a channel operation.

[wg_add_late.go](../testdata/models/wg_add_late.go) shows a common
mistake: it calls `wg.Add(1)` inside the goroutine, so `Wait` can run
before any `Add` and return at once. [wg_wait.go](../testdata/models/wg_wait.go)
is the pool from the top of this page fixed with a `WaitGroup`.

## Timers

A model that uses timers gets the [logical clock](time.md). Timers follow
Go 1.23 and later:

| Go | What happens |
| --- | --- |
| `time.After(d)`, `time.NewTimer(d)` | a one-shot timer that expires at now + d |
| `time.NewTicker(d)`, `time.Tick(d)` | a ticker every d (`NewTicker` panics for d <= 0, `Tick` returns nil) |
| `<-t.C`, `<-time.After(d)`, a timer in `select` | ready once the clock reaches the expiry. A ticker's value is the tick that was due, and ticks no one received are dropped |
| `t.Stop()` | true if the timer had not yet been received. No stale value is left |
| `t.Reset(d)` | expires at now + d, with the same result as `Stop` |
| `ticker.Stop()`, `ticker.Reset(d)` | as in Go |
| `len(t.C)`, `cap(t.C)` | 0: timer channels are unbuffered |

A timer fires at a "time passes" step for the calls blocked on it, in the
order the timers expire. Timers that expire together fire in every order.
A receive from a timer that has already expired gets the value at once.
Between ticks, nothing fires.

[chan_timeout.go](../testdata/models/chan_timeout.go) finds a client that
gives up after 2s on a server that sleeps 3s:

```go
select {
case <-reply:
	outcome = "reply"
case <-time.After(2 * time.Second):
	outcome = "timeout"
}
```

`time.AfterFunc` and package `context` are not supported yet. In place of
`AfterFunc`, start a goroutine that receives from `time.After`.

## Fairness

Goroutines are not fair unless you say so. A goroutine may stay unstarted
or ready forever, and a property about the future (`//tla:eventually`) can
fail because of it. Put `//tla:fair` (or `//tla:strong_fair`) on the
function that goroutines run to make them fair:

```go
//tla:fair
func consume(c chan int) {
	for v := range c {
		got += v
	}
}
```

A goroutine started by a fair action is as fair as that action.
Goroutines started by the same function with the same arguments share
one fairness key, as calls of an action do.

## Schedules

A step that went one way out of several writes the ways it took after
`choosing`. Several ready cases in a `select` give such a step, and so do
timers that fire at the same moment:

```text
Replay it: tla-go testdata/models/chan_select.go --replay 'Take() choosing 1'
```

The numbers count from 0, in source order for `select` cases. A schedule
step that has to choose but has no `choosing` stops with an error that
says how many ways there are.

## Limits

- `--max-tasks` counts action calls in flight, not goroutines. A
  goroutine runs because the model's code started it, so it is never cut.
  To keep the state finite, bound the actions that start goroutines with
  `//tla:max_calls`.
- **Deadlock** is opt-in, as for every model (`--check-deadlock`). A
  deadlock report lists each blocked call with its line.
- A channel operation blocks only as a statement of an action or of a
  goroutine:
  - `ch <- v`;
  - `v := <-ch`, `v, ok = <-ch` and `var v = <-ch`;
  - `<-ch` on its own;
  - `select`;
  - `for range ch`.

  A receive inside an expression (`n += <-ch`) is not supported. Nor is
  a channel operation that has to wait in a helper function, in `init`
  or in a rule (those run to the end in one step), or a function call in
  the target of a receive.
- Rules read channels (`len`, `cap`, comparing with nil) but don't send,
  receive or start goroutines.
- Channels and timers can't be map keys.
- Not yet: `sync.Cond`, `context`, `time.AfterFunc`.

## What the check does not do

- **The replay is skipped.** The compiled program's scheduler cannot be
  steered onto the trace, so the output says `Not replayed on the compiled
  Go code`. The interpreter follows the runtime's rules for channels.
  Each rule here has a model in `testdata/models/chan_*.go`.
- **`--engine tlc` refuses** channels, `select` and `go` statements and
  names the first one.
