# How it works

You don't need to know TLA+ to use tla-go. This page explains what happens
when you run it, and why you can trust the answer.

## From your file to an answer

```mermaid
flowchart LR
    M["Your Go model"] --> N["Native engine:<br/>every order of every call"] --> V["Verdict + shortest trace"]
    V --> R["Replay the trace on<br/>the compiled Go code"] --> A{"Same states?"}
    M --> T["Translated to TLA+"] --> C["TLC, the TLA+ checker<br/>(--engine tlc)"] --> X{"Same verdict?"}
    V --> X
    A -->|yes| OK["You get the answer"]
    X -->|yes| OK
    A -->|no| B["tla-go reports its own bug (exit 4)"]
    X -->|no| B
```

1. **tla-go reads your package** with `go/parser` and `go/types` and finds
   the state (package-level variables), the actions (exported functions
   without results) and the rules (exported `func() bool`).
2. **The native engine explores every state.** It starts from each initial
   state, tries every action with every argument from every state it
   reaches, and remembers each state by a fingerprint so it never repeats
   work. A call paused at `tla.Yield` or a mutex is a task, with its own
   frames, locals and deferred calls, and resuming it is a step too. It
   checks your rules in every state.
3. **The first broken rule comes with the shortest path to it**, because
   the search is breadth-first: every state one step away, then every state
   two steps away, and so on.
4. **The trace is replayed on your compiled code.** tla-go builds your
   files as a program, makes the same calls in the same order with real
   goroutines stopped at `tla.Yield`, and compares every state. The
   interpreter is checked against the Go compiler on every counterexample.
5. **With `--engine tlc`, TLC checks a translation too.** tla-go translates
   the model to TLA+, runs TLC v1.8.0 on it, and requires the same verdict,
   the same rule, the same number of distinct states on a pass and the same
   trace length on a violation.

## States

A state is the value of every package-level variable plus the calls in
flight. tla-go writes it as canonical bytes: objects are numbered in the
order they are first reached, so where an object sits in memory doesn't
matter, but which names share an object does. Slices keep
sharing an array between steps, and which ones overlap counts, but a
slice's spare capacity is not part of the bytes. The fingerprint is
FNV-128 of those bytes.

A call that changes nothing (no variable, no task) is not a step: that is
how an early `return` says when an action is allowed, and why TLC's
translation has `vars' # vars` in every action.

## Liveness

For a property about the future, tla-go builds the whole state graph, keeps
the states a counterexample may stay in, splits them into strongly
connected components and looks for one where every fair action is honoured
(Emerson and Lei's fair-cycle algorithm handles strong fairness). The
counterexample enters that component by a shortest path and loops through
it, or stutters. TLC checks the same formula (`<>P`, `[]<>P`, `<>[]P`,
`P ~> Q`) with `WF_vars`/`SF_vars` in `Spec`.

## Why not just write tests?

A test checks one order of calls that you thought of. tla-go checks every
order, including the ones you'd never think to write: two requests
overlapping, a retry after a failure, a write landing after a pause.

## Checked against the compiler

A counterexample is replayed on the compiled code, but a model that passes
has no trace to replay. So the interpreter is also fuzzed:
`TestFuzzAgainstGo` writes random Go programs, runs them in the
interpreter and compiled, and compares every variable after every step. A
difference is shrunk to a few lines. A small batch runs with the tests. To
run more:

```bash
TLA_GO_FUZZ=50 TLA_GO_FUZZ_SEED=1000 go test -run Fuzz -timeout 30m ./internal/replay
```

The programs cover the sequential language: integers, floats, strings,
structs, arrays, slices, maps, pointers, closures, methods, interfaces,
generics, `defer`, `recover`,
loops, `switch`, `fmt`, and calls paused at `tla.Yield`. They do not cover
channels, goroutines or package sync, whose order Go itself does not fix.

## Limits

- A pass means nothing broke **for the values and sizes tla-go tried**
  (see [Writing models](models.md#which-values-tla-go-tries)). It is not a
  proof for every input.
- A pass is about the model. When the model is a copy of your code, keep
  them in step; when it is your code, it covers the functions in the
  package you gave.
- Go tla-go can't run stops the check and names the line; see
  [Go support](go-support.md).
