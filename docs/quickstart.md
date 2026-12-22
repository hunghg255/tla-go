# Quickstart

Check your first Go model in five minutes. To try one without installing
anything, open the [playground](https://hunghg255.github.io/tla-go/playground.html):
it runs the checker in your browser.

## Install

```bash
go install github.com/hunghg255/tla-go/cmd/tla-go@latest
```

tla-go needs Go 1.22 or later. The default engine needs nothing else.
`--engine tlc` needs Java 11 or later on `PATH`; tla-go downloads the
pinned TLC jar on first use.

## A model with a bug

Make a folder for the model and add the `tla` package to its module:

```bash
mkdir -p model && cd model && go mod init example.com/model && go get github.com/hunghg255/tla-go/tla
```

Write `tickets.go`: two people buy the last ticket at the same time.

```go
package tickets

import "github.com/hunghg255/tla-go/tla"

var tickets = 1
var sold = 0

func Buy() {
	if tickets > 0 {
		tla.Yield() // waiting for the payment: another Buy can run here
		tickets--
		sold++
	}
}

func NeverOversold() bool {
	return sold <= 1
}
```

- `tickets` and `sold` are the **state**.
- `Buy` is an **action**: tla-go calls it in every order, up to two calls
  at once, and pauses each at `tla.Yield()`.
- `NeverOversold` is a **rule**: it must hold in every state.

## Run it

```bash
tla-go tickets.go
```

```text
Checking tickets.go: 2 state variables, 1 actions, 1 invariants and checks, 0 properties, 1 initial states.
Error: Invariant NeverOversold is violated.
Error: The behavior up to this point is:
State 1: <Initial predicate>
  tickets = 1
  sold = 0

State 2: <Buy() [task 1]>
  tickets = 1
  sold = 0
  (Buy() [task 1] paused at line 10)

State 3: <Buy() [task 2]>
  tickets = 1
  sold = 0
  (Buy() [task 1] paused at line 10)
  (Buy() [task 2] paused at line 10)

State 4: <Buy() resumes [task 1]>
  tickets = 0
  sold = 1
  (Buy() [task 2] paused at line 10)

State 5: <Buy() resumes [task 2]>
  tickets = -1
  sold = 2
...
Replay it: tla-go tickets.go --replay 'Buy(); Buy(); resume 1; resume 2'
Replayed on the compiled Go code: it reaches the same states.
```

Both buyers saw one ticket before either paid. The last line says the same
steps, run as real Go with real goroutines, reach the same states. The exit
status is 12.

## Fix it

Check again after the pause:

```go
func Buy() {
	if tickets > 0 {
		tla.Yield()
		if tickets == 0 {
			return // sold out while we waited
		}
		tickets--
		sold++
	}
}
```

```bash
tla-go tickets.go --replay 'Buy(); Buy(); resume 1; resume 2'
```

The old schedule now runs to its end with no error: the second buyer
returns after its pause. Then run the full check, `tla-go tickets.go`,
which passes too.

## Next

- [Writing models](models.md): state, actions, rules, values, directives
- [Properties](properties.md): "eventually", fairness, step rules
- [Concurrency and the real code](concurrency.md): `tla.Yield`, mutexes,
  replay
- [CLI reference](cli.md), [Go API](api.md),
  [Coding agents](coding-agents.md)
