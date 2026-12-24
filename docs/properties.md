# Properties

A rule from [Writing models](models.md) says a bad state is never reached:
"the balance is never negative". Some promises are about the future
instead: "every job eventually finishes", "a message is eventually
delivered". Tests can't check these, because a test always stops. tla-go
can, with the directives on this page.

## The shortest example: a job that must finish

```go
package job

type Status string

const (
	Queued  Status = "queued"
	Running Status = "running"
	Done    Status = "done"
)

var status = Queued

func Start() {
	if status != Queued {
		return
	}
	status = Running
}

func Finish() {
	if status != Running {
		return
	}
	status = Done
}

//tla:eventually
func Finishes() bool {
	return status == Done
}
```

```text
$ tla-go examples/job/job.go
Error: Temporal property Finishes was violated.
Error: The following behavior constitutes a counter-example:
State 1: <Initial predicate>
  status = "queued"

State 2: Stuttering
```

`Stuttering` means nothing happens ever again. Nothing in the file says
that `Start` or `Finish` is ever called, so a job that sits forever is a
legal run.

## Fairness: say which actions are sure to happen

An action is *fair* when the system promises to run it whenever it can.
Mark both actions `//tla:fair` and the run passes, with 3 distinct states.
Mark only `Finish` and it still fails: nothing promises that `Start` is
ever called.

Mark an action fair only where the real system makes that promise. A
scheduler that retries makes it. A user who may never click doesn't.

## All the directives

| Directive | The function must... |
| --- | --- |
| `//tla:eventually` | return `true` at some point |
| `//tla:always_eventually` | return `true` again and again, forever |
| `//tla:eventually_always` | return `true` from some point on, forever |
| `//tla:leads_to Other` | be followed by `Other()` returning `true`, every time it returns `true` |
| `//tla:always` | return `true` for every step; `tla.Old(x)` reads `x` before the step |
| `//tla:fair`, `//tla:strong_fair` | (on an action) run when it can; see below |
| `//tla:constraint` | return `true` for every state the search goes on from |

A property takes no parameters and returns a `bool`. `Other` in `leads_to`
can be an unexported helper. If a property crashes with a Go runtime
error, the check fails, as it does for a rule.

## Strong fairness: an action that keeps being switched off

`//tla:fair` covers an action that, from some point on, can run without a
break. It doesn't cover one that other steps keep switching off:

```go
package flap

type Server string

const (
	Up   Server = "up"
	Down Server = "down"
)

var server = Up
var isSent = false

//tla:fair
func Flap() {
	if server == Up {
		server = Down
	} else {
		server = Up
	}
}

//tla:fair
func Send() {
	if server == Down || isSent {
		return
	}
	isSent = true
}

//tla:eventually
func Delivers() bool {
	return isSent
}
```

```text
$ tla-go examples/flap/flap.go
Error: Temporal property Delivers was violated.
Error: The following behavior constitutes a counter-example:
State 1: <Initial predicate>
  server = "up"
  isSent = false

State 2: <Flap()>
  server = "down"
  isSent = false

Back to state 1: <Flap()>
```

`Back to state 1` means the run loops forever: the server flaps up and
down, and `Send` is never called while the server is up. Mark `Send`
`//tla:strong_fair` and the run passes. Strong fairness promises the call
when the action can run again and again, even with breaks in between.

Fairness applies to each argument list separately: `//tla:fair` on
`Send(to Peer)` makes `Send(A)` and `Send(B)` each fair. For a call paused
at `tla.Yield`, fairness also covers resuming it.

## One state leads to another

```go
func isDone() bool { return status == Done }

//tla:leads_to isDone
func IsRunning() bool { return status == Running }
```

With both actions fair, the run passes: every state where the job is
running is followed by one where it is done.

## A rule about each step

An `//tla:always` rule reads the state after the step as usual, and the
state before it with `tla.Old`:

```go
var count = 0

//tla:values by 1, 2
func Step(by int) {
	if count < 4 {
		count += by
	}
}

func Reset() {
	if count == 5 {
		count = 0
	}
}

//tla:always
func NeverDecreases() bool {
	return count >= tla.Old(count)
}
```

```text
Error: Action property NeverDecreases is violated.
...
State 5: <Reset()>
  count = 0
```

A pointer, channel or error keeps its identity across the step:
`tla.Old(leader) == leader` holds when `leader` points to the same object,
even if its fields changed. `tla.Old(leader).Term` is the field's value
before the step.

The last step is the one that broke the rule. In a model with
`tla.Yield`, a step is one stretch of a call between yields.

## Limit the search with a constraint

`//tla:constraint` doesn't check anything. It tells tla-go where to stop
searching:

```go
var count = 0

func Increment() { count++ }

//tla:constraint
func Small() bool { return count < 3 }

func NotNegative() bool { return count >= 0 }
```

The run passes with 3 distinct states (`count` is 0, 1 or 2). As in TLC,
the state where the constraint cuts (`count = 3`) is still checked against
the rules, but the search doesn't go on from it, and it is not counted.
A bug that needs `count = 4` is outside the search: say what each
constraint leaves out.

## How tla-go checks these

TLC checks the translation (`--engine tlc`): each property becomes a TLA+
`PROPERTY` (`<>P`, `[]<>P`, `<>[]P`, `P ~> Q`, and `[][A]_vars` for
`//tla:always`), fairness becomes `WF_vars` or `SF_vars` of each action's
start and resume in `Spec`, and each constraint a `CONSTRAINT`.

The native engine builds the same state graph and, for each property,
looks for a fair cycle that breaks it: it keeps the states a
counterexample may stay in, splits them into strongly connected components
(Tarjan), and checks each component for fairness with Emerson and Lei's
fair-cycle algorithm (dropping the states that enable a strongly fair
action never taken, and splitting again). It enters the first fair
component by a shortest path and loops through it, or stutters when
nothing must happen.
