# Go API

Use the API to run tla-go from your own tools and tests: check a model,
run one schedule, or translate a model to TLA+, and read the result as Go
values instead of text.

```bash
go get github.com/hunghg255/tla-go
```

## A test that model-checks

```go
package bank_test

import (
	"testing"

	tlago "github.com/hunghg255/tla-go"
)

func TestBankModel(t *testing.T) {
	res, err := tlago.Check([]string{"model/bank.go"}, tlago.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != tlago.Pass {
		for _, step := range res.Trace {
			t.Log(step.Label, step.State)
		}
		t.Fatalf("%s: %s\nreplay: tla-go model/bank.go --replay '%s'", res.Status, res.Message, res.Schedule)
	}
}
```

A model is its own package (it has its own package-level state), so keep
it in a folder of its own, such as `model/`, and give its path.

## `Check`

`Check(paths []string, opts Options) (*Result, error)` checks the model in
`paths` (Go files of one package, or a directory) with the native engine.
The error is for a model that doesn't load or type-check; a model that uses
Go tla-go can't run is a `Result` with status `unsupported`.

`Check` doesn't run TLC or replay on the compiled code; the command line
does both (`--engine tlc`, and the replay after each violation).

| `Options` field | Meaning |
| --- | --- |
| `MaxStates` | Stop after this many distinct states (default 1,000,000) |
| `MaxTasks` | Calls in flight at once (default 2) |
| `MaxLen` | Longest slice or map tried (default 2) |
| `IntMin`, `IntMax` | Ints tried (default -3..3; 0..0 means the default) |
| `Strings` | Strings tried (default `""`, `"a"`, `"b"`) |
| `CheckDeadlock` | Fail on a state where no action changes anything |
| `StrictPanics` | Fail on panics the model raises itself |
| `Expect` | Error variables a panic may carry without failing, with `StrictPanics` |
| `ClockStep` | How far one "time passes" step moves the clock (default 1s; see [Logical time](time.md)) |
| `MaxClockSteps` | How often time may pass in a behavior (0 means the default, 3; below 0, never) |
| `FairClock` | Time passing is weakly fair, for properties |

| `Result` field | What it holds |
| --- | --- |
| `Status` | `pass`, `invariant-violation`, `step-rule-violation`, `runtime-error`, `panic`, `deadlock`, `property-violation`, `max-states` or `unsupported` |
| `Rule` | The rule or property that broke |
| `Message` | The first line the command line prints |
| `Trace` | The steps, from the initial state |
| `LoopTo`, `Stutter` | For a property: the state the trace loops back to (1-based), or that it ends by doing nothing forever |
| `Failed` | The call that crashed after the trace, if any |
| `Schedule` | The trace as a schedule for `Run` and `--replay` |
| `ExitCode` | The command line's exit code for this verdict |
| `Generated`, `Distinct`, `Depth` | The search's counts |

Each `Step` has the `Action` that led to it (`""` for the initial state),
the `Label` the trace prints, the `State` (each variable's value, formatted
as the trace prints it), the `Tasks` in flight and, for a model that reads
the clock, its's `Time` (`start+2s`). A step where time passes
has `Action` `""` and a `Label` such as `time passes to start+2s`.

## `Run`

`Run(paths []string, schedule string, opts Options) (*Result, error)` runs
one schedule, checking the rules after each step, then runs the same calls
on the compiled Go code when the `go` command is installed. It returns an
error if the schedule doesn't fit the model (an unknown action), or if the
compiled code doesn't reach the same states.

```go
res, err := tlago.Run([]string{"model/counter.go"}, "Increment(); Increment(); resume 1; resume 2", tlago.Options{})
```

## `TLA`

`TLA(paths []string, opts Options) (module, config string, err error)`
returns the TLA+ module (`TlaGoModel`) and TLC configuration the command
line checks with `--engine tlc`. The error names the line the translator
can't take.
