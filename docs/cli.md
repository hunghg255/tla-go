# CLI reference

Every way to run `tla-go`, every option, and what each exit code means.

```bash
tla-go [options] model.go [more.go | dir ...]
tla-go [TLC options] Spec.tla
tla-go --explain model.go [...]
```

| Form | What it does |
| --- | --- |
| `tla-go model.go` | Checks the Go model with the native engine; replays any counterexample on the compiled code |
| `tla-go --engine tlc model.go` | Translates the model to TLA+, checks it with TLC, and cross-checks TLC's verdict against the native engine |
| `tla-go Spec.tla` | Checks a plain TLA+ spec with the `Spec.cfg` next to it, as TLC would |
| `tla-go --explain model.go` | Prints, as JSON, what is checked and why; no check |

A name that ends in `.go`, or a directory, is a Go model (a directory is
one package: every non-test `.go` file in it). Any other name is a TLA+
spec. A quoted glob such as `'models/*.go'` expands to every match, in
sorted order, and each file is checked as a model of its own. Options can
come before or after the files.

With more than one file, tla-go prints `Checking <file>` before each one
and exits with the first code that isn't 0.

## Options for a Go model

| Option | Meaning |
| --- | --- |
| `--max-states N` | Stop after N distinct states (default 1,000,000; exit 2: the search is incomplete) |
| `--max-tasks N` | Action calls in flight at once, paused at `tla.Yield`, a mutex or a channel (default 2); goroutines are not counted |
| `--check-deadlock` | Fail on a state where no action changes anything (exit 11) |
| `--strict-panics`, `--crashes` | Fail on panics the model raises itself too, not only Go runtime errors |
| `--expect ErrX` | With `--strict-panics`, a panic carrying the error variable `ErrX` (`errors.Is`) refuses the call; repeat it for more |
| `--int-range A..B` | Ints tried for int parameters and `//tla:any` variables (default -3..3) |
| `--strings a,b,...` | Strings tried (default `""`, `a`, `b`) |
| `--max-len N` | Longest slice, and most keys of a map, tried (default 2) |
| `--clock-step D` | For a model that reads the clock (`time.Now`, `Since`, `Until`, `Sleep`): how far one "time passes" step moves the clock (a Go duration, default `1s`); see [Logical time](time.md) |
| `--max-clock-steps N` | How often time may pass in one behavior (default 3; 0: time never passes) |
| `--fair-clock` | Time passing is weakly fair: for properties, a behavior does not stop while time can still pass |
| `--engine native\|tlc` | `native` (default) runs the Go model in tla-go's interpreter; `tlc` translates it to TLA+, checks it with TLC and cross-checks with `native` |
| `--no-cross-check` | With `--engine tlc`, print TLC's output and verdict without running the native engine |
| `--replay SCHEDULE` | Run one schedule (the `Replay it:` line of a violation) instead of the search; see [Concurrency](concurrency.md#run-one-schedule---replay). A step that chose among ready `select` cases or timers ends `choosing N...` ([Channels](channels.md#schedules)) |
| `--no-replay` | Don't run a counterexample on the compiled Go code |
| `--emit-tla DIR` | Write the TLA+ module and its config (`TlaGoModel.tla`, `TlaGoModel.cfg`) to DIR |
| `--frame` | Print the outline of the model's TLA+ (variables, initial state, actions with their argument sets, rules) before the check |
| `--explain` | Print, as JSON, which functions are actions, rules or properties, and why anything is skipped |
| `-h`, `--help` | Show the usage |

### `--frame`

```text
$ tla-go --frame examples/bank/bank.go
---- MODULE Frame ----
VARIABLES balances, tasks
Init ==
  /\ balances = (("alice" :> 2) @@ ("bob" :> 2))
  /\ tasks = <<>>

Next ==
  \/ \E args \in {<<"alice", "alice", (-3)>>, ...} : Transfer_Start(args)
  \/ \E args \in {...} : Transfer_Resume(args)

Spec == Init /\ [][Next]_vars

====
SPECIFICATION Spec
INVARIANTS
  NoOverdraft
CHECK_DEADLOCK FALSE
```

It is an outline to read, not the module TLC checks: `--emit-tla DIR`
writes that one. A model the translator can't take prints a warning and is
still checked natively.

## TLC's options

TLC's own options pass through to a TLA+ spec, all of them, as TLC takes
them. A Go model takes them only with `--engine tlc`, and only the ones
that leave tla-go able to read TLC's verdict and cross-check it:

| Option | Go model with `--engine tlc` |
| --- | --- |
| `-workers N\|auto`, `-maxSetSize N`, `-lncheck`, `-fp`, `-fpbits`, `-fpmem`, `-checkpoint`, `-dump`, `-dumpTrace`, `-userFile`, `-seed`, `-aril`, `-depth`, `-deadlock`, `-cleanup`, `-gzip`, `-terse`, `-nowarning` | Passed on |
| `-config` | Refused: tla-go writes the configuration |
| `-continue` | Refused: tla-go stops at the first broken rule to replay it |
| `-inv`, `-invlevel`, `-postCondition` | Refused: write the rule as a Go function |
| `-simulate`, `-generate`, `-dfid` | Refused: the cross-check compares a full breadth-first search |
| `-difftrace`, `-view`, `-tool` | Refused: tla-go reads TLC's full states |
| `-metadir`, `-recover`, `-coverage`, `-debugger`, `-generateSpecTE`, `-teSpecOutDir`, `-loadTrace`, `-messagesAsErrors`, `-suppressMessages` | Refused |

To use a refused option anyway, write the translation with
`--emit-tla DIR` and check `DIR/TlaGoModel.tla` as a spec.

## Environment

| Variable | Meaning |
| --- | --- |
| `TLA2TOOLS_JAR` | Use this TLC jar instead of downloading the pinned release |
| `TLA_GO_CACHE_DIR` | Where the downloaded TLC jar is kept (default: the user cache directory, `tla-go`) |
| `TLA_GO_TLC_TESTS` | `1` makes `go test` download TLC and cross-check every model |

TLC is v1.8.0 (`tla2tools.jar`, SHA-256 checked) and needs Java 11 or
later on `PATH`. The native engine and the replay need neither Java nor TLC;
the replay needs the `go` command.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | No rule broke |
| 1 | The command line is wrong, or a TLC option doesn't apply to a Go model |
| 2 | Stopped at `--max-states`; the search is incomplete |
| 3 | The model uses Go tla-go can't run (or, with `--engine tlc`, can't translate), or has nothing to check: no action and no rule |
| 4 | TLC's verdict disagrees with the native engine, or the compiled code doesn't follow a trace: a bug in tla-go |
| 5 | TLC couldn't run (no Java, no jar) |
| 11 | A deadlock was reached (`--check-deadlock`) |
| 12 | A rule or a `//tla:always` rule broke, or a call crashed (a Go runtime error; any panic with `--strict-panics`) |
| 13 | A property about the future broke |

When a check passes, a `Warning:` line names each action that never changed
the state. The exit code stays 0.

A TLA+ spec exits with TLC's own code (10 assumption, 11 deadlock, 12
safety, 13 liveness, 14 `Assert`, 75-77 evaluation errors, 150-151 parse
errors, 255 other).
