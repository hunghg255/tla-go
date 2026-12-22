# tla-go

Find the bugs your Go tests miss. tla-go model-checks a plain Go file: it
calls every exported function with every argument, in every order, pauses
calls where you say another may run in between, and checks your rules in
every state it reaches. When a rule breaks it prints the shortest sequence
of calls that breaks it, replays that sequence on the real, compiled code,
and gives you a schedule to rerun it after a fix.

It is the Go counterpart of [tla-py](https://github.com/theexperiencecompany/tla-py)
and [tla-ts](https://github.com/aidenybai/tla-ts): the same model
conventions, the same TLC-style output, the same exit codes, and an
optional cross-check against [TLC](https://github.com/tlaplus/tlaplus), the
TLA+ model checker.

Try it in the browser: [the playground](https://hunghg255.github.io/tla-go/playground.html).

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

var count, finished int

//tla:max_calls 2
func Increment() {
	seen := count
	tla.Yield() // another call may run here
	count = seen + 1
	finished++
}

func CountsEveryIncrement() bool {
	return count == finished
}
```

```text
Checking lostupdate.go: 2 state variables, 1 actions, 1 invariants and checks, 0 properties, 1 initial states.
Error: Invariant CountsEveryIncrement is violated.
Error: The behavior up to this point is:
State 1: <Initial predicate>
  count = 0
  finished = 0
...
State 5: <Increment() resumes [task 2]>
  count = 1
  finished = 2
  (Increment() started 2 of 2 times)

8 states generated, 8 distinct states found, 2 states left on queue.
The depth of the complete state graph search is 5.
Finished in 0s.
Replay it: tla-go lostupdate.go --replay 'Increment(); Increment(); resume 1; resume 2'
Replayed on the compiled Go code: it reaches the same states.
```

| Go | Meaning |
| --- | --- |
| package-level `var` | state; initializers (then `func init`) give the initial state |
| exported func, no results | an action, called with every argument combination; a call that changes nothing is not a step |
| exported `func() bool` | a rule (invariant), checked in every state |
| `tla.Yield()` | the call pauses here and other calls may run |
| `sync.Mutex` | blocks as in Go |
| `tla.Assume(cond)`, a model's own `panic` | the call is refused (`--crashes` reports panics) |
| Go runtime error | a bug |
| `//tla:values`, `//tla:max_calls`, `//tla:expected`, `//tla:any` | inputs and bounds |
| `//tla:eventually`, `//tla:leads_to`, `//tla:always`, `//tla:fair`, `//tla:constraint`... | properties about the future and about each step |

## Documentation

The documentation is also a website: https://hunghg255.github.io/tla-go/
(tiếng Việt: https://hunghg255.github.io/tla-go/vi/, [docs/vi](docs/vi/quickstart.md))

- [Quickstart](docs/quickstart.md)
- [Writing models](docs/models.md): state, actions, rules, values, directives
- [Properties](docs/properties.md): "eventually", fairness, step rules, constraints
- [Concurrency and the real code](docs/concurrency.md): `tla.Yield`, mutexes, replay, `--replay`, crash mode
- [Go support](docs/go-support.md): what each engine runs
- [CLI reference](docs/cli.md): every option, TLC options, exit codes
- [Go API](docs/api.md): `tlago.Check`, `tlago.Run`, `tlago.TLA`
- [Logical time](docs/time.md): `time.Now`, `time.Sleep` and deadlines on a clock the checker moves
- [Channels and goroutines](docs/channels.md): `chan`, `select`, `go`, `sync.WaitGroup`, timers
- [How it works](docs/how-it-works.md)
- [Finding bugs](docs/finding-bugs.md): a method for scanning a codebase, alone or with agents
- [Checking real code](docs/real-code.md): `path.Clean`, `x/mod/semver`, `sony/gobreaker`
- [Coding agents](docs/coding-agents.md): prompts, [`llms.txt`](docs/llms.txt), and skills in [`skills/`](skills)
- [Parity with tla-py and tla-ts](docs/parity.md): what is done and the roadmap

## Engines

- **native** (default): an interpreter built on `go/types` runs the model;
  breadth-first, so traces are shortest; liveness with fairness by fair
  cycles. Needs nothing but Go.
- **tlc** (`--engine tlc`): the model is translated to TLA+ and checked by
  TLC v1.8.0 (downloaded and checksum-verified, or `TLA2TOOLS_JAR`; needs
  Java), and the verdict, rule, state count and trace length must agree with
  the native engine, or tla-go exits 4.
- **replay**: every safety counterexample is run on the compiled code, with
  real goroutines stopped at `tla.Yield`, and every state compared.

## Development

```bash
go vet ./... && go test ./...
```

```bash
TLA_GO_TLC_TESTS=1 go test ./...
```

The second also downloads TLC and checks that it agrees on every model in
`examples/` and `testdata/models/` (each test model states its verdict in a
`// want:` line). See [AGENTS.md](AGENTS.md) for the rules of the codebase.
