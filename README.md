# tla-go

Find the bugs your Go tests miss. tla-go model-checks a plain Go file: it
calls every exported function with every argument, in every order, pauses
calls where you say another may run in between, and checks your rules in
every state it reaches. When a rule breaks it prints the shortest sequence
of calls that breaks it, TLC-style, and replays that sequence on the real,
compiled code.

It is the Go counterpart of [tla-py](https://github.com/theexperiencecompany/tla-py)
and [tla-ts](https://github.com/aidenybai/tla-ts): the same model
conventions, the same output, the same exit codes, and the same optional
cross-check against [TLC](https://github.com/tlaplus/tlaplus), the TLA+
model checker.

```bash
go install github.com/hunghg255/tla-go/cmd/tla-go@latest
```

```bash
tla-go examples/lostupdate/lostupdate.go
```

## A model

```go
// Two increments read the count, wait, then write it back: one is lost.
package lostupdate

import "github.com/hunghg255/tla-go/tla"

var count, started, finished int

func Increment() {
	if started == 2 {
		return
	}
	started++
	seen := count
	tla.Yield() // another call may run here
	count = seen + 1
	finished++
}

func CountsEveryIncrement() bool {
	return count == finished
}
```

```
Checking lostupdate.go: 3 state variables, 1 actions, 1 invariants and checks, 0 properties, 1 initial states.
Error: Invariant CountsEveryIncrement is violated.
Error: The behavior up to this point is:
State 1: <Initial predicate>
  count = 0
  ...
State 5: <Increment() resumes [task 2]>
  count = 1
  started = 2
  finished = 2

8 states generated, 8 distinct states found, 2 states left on queue.
The depth of the complete state graph search is 5.
Finished in 0s.
Replayed on the compiled Go code: it reaches the same states.
```

The rules of a model:

| Go | Meaning |
| --- | --- |
| package-level `var` | state; initializers give the initial state |
| exported func, no results | an action; called with every argument combination |
| exported func, no params, returns `bool` | an invariant, checked in every state |
| `tla.Yield()` | a point where the call pauses and other calls may run |
| `sync.Mutex` `Lock`/`Unlock`/`TryLock` | real blocking: a call waits while the mutex is held |
| `tla.Assume(cond)` | the call is not possible when `cond` is false |
| `panic(...)` in the model | the call is refused (use `--strict-panics` to make it a bug) |
| Go runtime error (index, nil map, divide by zero...) | a bug |
| unexported functions | helpers, run as ordinary code |

A call that changes nothing is not a step.

### Directives

Write them in the comment just above the declaration.

| Directive | On | Meaning |
| --- | --- | --- |
| `//tla:fair` | action | weak fairness: if it stays possible, it happens |
| `//tla:strong_fair` | action | strong fairness: if it is possible again and again, it happens |
| `//tla:eventually` | rule | true at some point of every behavior |
| `//tla:always_eventually` | rule | true again and again |
| `//tla:eventually_always` | rule | true from some point on |
| `//tla:leads_to Other` | rule | whenever it is true, `Other` is true then or later |
| `//tla:always` | rule | a rule about each step; `tla.Old(x)` is `x` before the step |
| `//tla:constraint` | rule | states where it is false are not explored (like a TLC CONSTRAINT) |
| `//tla:values p v1, v2` | action | the values to try for parameter `p` (Go expressions) |
| `//tla:any` | var | start once from every value of its type |
| `//tla:ignore` | func | not checked |

Properties about the future (`eventually` and the rest) are checked over
the whole state graph, with fairness; a counterexample ends in a loop
("Back to state k") or in stuttering.

### Values tried

- `bool`: both; ints: `-3..3` (`--int-range`); strings: `""`, `"a"`, `"b"` (`--strings`)
- a named type with declared constants: those constants
- structs and arrays: every combination of their fields and elements
- slices and maps: up to `--max-len` elements (default 2); pointers to structs: `nil` and a pointer to each struct value

`tla-go --explain model.go` prints, as JSON, what is state, which functions
are actions, rules and properties, how many argument lists each action gets,
and why anything is skipped.

## Engines

**native** (default) runs the Go model in an interpreter built on
`go/parser` and `go/types`: calls paused at `tla.Yield` or a mutex are
resumable tasks, states are canonical encodings (aliasing preserved) with
128-bit fingerprints, the search is breadth-first, so traces are shortest.
Up to `--max-tasks` calls (default 2) are in flight at once.

**tlc** (`--engine tlc`) translates the model to TLA+ (each call a record of
program counter and locals, loops to recursive operators, maps to functions,
slices to sequences, structs to records), checks it with TLC v1.8.0, and
then runs the native engine too: the verdict, the rule, the number of
distinct states, and on a safety violation the trace length must agree, or
tla-go exits 4. It needs Java; TLC's jar is downloaded once and its SHA-256
checked (or set `TLA2TOOLS_JAR`). `--emit-tla DIR` writes the translation,
`--frame` prints its outline. A `.tla` file is passed straight to TLC with
its `.cfg`.

**Replay.** After a safety violation, tla-go builds the model's files as a
program with a small main that makes the trace's calls in order, runs each
call in a goroutine that stops at `tla.Yield` exactly as in the trace, and
compares every state with the trace (and the broken rule's result).
A disagreement is a bug in tla-go and exits 4. Use `--no-replay` to skip it;
it is skipped when `go` is not installed or a call in the trace waits on a
mutex.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | no rule broke |
| 1 | bad command line |
| 2 | stopped at `--max-states` |
| 3 | the model uses Go tla-go cannot run |
| 4 | TLC, the native engine, or the compiled code disagree |
| 5 | TLC could not run |
| 11 | deadlock (`--check-deadlock`) |
| 12 | a rule broke or the code crashed |
| 13 | a property about the future broke |

## Limits

- Not supported: `go` statements, channels, `select`, closures, type
  switches and assertions, goroutines other than the ones tla-go makes.
  Model the concurrency with actions and `tla.Yield`.
- Slices are values in the state: capacity is not part of a state, and an
  empty slice is the same as `nil`.
- Map iteration is in key order (sorted) natively and in the TLA+
  translation, never random.
- The TLA+ translation does not model integer overflow, error values,
  `strings`/`strconv`/`fmt` functions, `defer` other than `defer mu.Unlock()`
  at the top of an action, or `tla.Yield` inside a loop; such models are
  checked with the native engine only.

## Examples

`examples/` holds `counter`, `bank` (negative transfer), `tickets`
(oversold), `lostupdate`, `mutex` (the fix), `job` (liveness and fairness)
and `flap` (strong fairness). `testdata/models/` holds the test suite's
models, each with the verdict it must give.

```bash
go test ./...
```

```bash
TLA2TOOLS_JAR=/path/to/tla2tools.jar go test ./...
```

The second also checks that TLC agrees on every model.
