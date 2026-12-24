# Writing models

A model is the Go file you give tla-go. It is plain Go that compiles with
`go build`, with no special syntax: tla-go reads it with `go/parser` and
`go/types`. This page shows how tla-go reads one, so you can write your own
and trust what a pass means.

## A complete model

```go
// account.go
package account

var balance = 3

//tla:values amount 1, 2
func Withdraw(amount int) {
	if balance < amount {
		return // not enough money: nothing happens
	}
	balance -= amount
}

//tla:values amount 1, 2
func Deposit(amount int) {
	if balance+amount > 3 {
		return // cap the balance so the search ends
	}
	balance += amount
}

func NeverOverdrawn() bool {
	return balance >= 0
}
```

```text
$ tla-go account.go
Checking account.go: 1 state variables, 2 actions, 1 invariants and checks, 0 properties, 1 initial states.
Model checking completed. No error has been found.
...
```

Change the guard in `Withdraw` to `if balance < 1` and the run fails after
two calls of `Withdraw(2)`, with `balance = -1`.

tla-go looks for three things in the package: state, actions and rules.

## State: the package-level variables

Every package-level `var` is part of the state. A state is one set of
values for all of them. Initializers give the first state, in Go's
initialization order; `func init()` runs after them, as in Go (the TLA+
translation does not take `func init`, so prefer initializers).

`//tla:any` on a variable without an initializer starts the check once from
every value of its type:

```go
//tla:any
var holder Owner // starts as each constant of type Owner
```

A model can be one file, several files of one package, or a directory
(every non-test `.go` file in it). Error variables
(`var ErrFull = errors.New("full")`) are state too; they never change, so
they cost nothing.

## Actions: exported functions without results

tla-go calls every exported function that returns nothing, with every
argument value, from every state, in every order. These functions are the
actions.

- A call that changes nothing, like the early `return` in `Withdraw`, is not
  a step. That is how you say *when* an action is allowed.
- `tla.Assume(cond)` refuses the call when `cond` is false: the same as an
  early return, but it reads as a precondition.
- A `panic` the model raises itself refuses the call, as if it never
  happened. `--strict-panics` (or `--crashes`) reports these too, except the
  ones an action declares with `//tla:expected ErrX`. A panic that the
  model recovers from (`defer` and `recover`) is neither: the call goes on
  as in Go, and its changes stay.
- A Go runtime error (index out of range, nil map write, division by zero,
  nil pointer dereference) is a bug and
  fails the check (exit 12).
- `//tla:max_calls N` lets an action start at most N times in a behavior,
  for requests that arrive a bounded number of times. Only calls that are
  steps count.
- Methods, unexported functions and functions that return values are
  helpers: actions and rules call them as ordinary Go.

## Rules: what must always be true

An exported function that takes nothing and returns `bool` is a rule
(TLA+ calls it an invariant). tla-go checks it in every state. If it ever
returns `false`, you get the shortest sequence of calls that led there. If
it crashes, the check fails too.

> **The rule is the part only you can write.** Your code says *how* things
> change. It never says what *correct* means. Write the rule as one plain
> sentence first ("the balance never goes negative"), then as Go.

For rules about the future ("every job eventually finishes") and rules
about each step, see [Properties](properties.md).

## Which values tla-go tries

tla-go can't try every `int` or `string`, so it tries a few values of each
type:

| Type | Values tried |
| --- | --- |
| `bool` | `false`, `true` |
| integers | -3 to 3 (`--int-range A..B`); unsigned types from 0 |
| floats | -1, 0, 0.5, 1 |
| `string` | `""`, `"a"`, `"b"` (`--strings a,b,...`) |
| a named type with declared constants | exactly those constants (the Go enum idiom) |
| struct, array | every combination of fields or elements |
| slice | `nil` and every slice up to `--max-len` long (default 2) |
| map | every map with up to `--max-len` keys |
| pointer to a struct | `nil` and a pointer to each struct value |
| anything else | not tried: give the parameter a named type with constants, or `//tla:values` |

`//tla:values param v1, v2, ...` lists the exact values for one parameter,
as Go constant expressions:

```go
//tla:values amount 99, 100, 101
func Charge(amount int) { ... }
```

A pass means nothing broke **for these values**. If your code has an
important boundary, such as a limit of 100, put it in `//tla:values`.

## Directives

Write them in the doc comment just above the declaration.

| Directive | On | Meaning |
| --- | --- | --- |
| `//tla:values p v1, v2` | action | the values to try for parameter `p` |
| `//tla:max_calls N` | action | at most N starts per behavior |
| `//tla:expected ErrX` | action | with `--strict-panics`, a panic carrying `ErrX` (`errors.Is`) refuses the call |
| `//tla:fair`, `//tla:strong_fair` | action | fairness, see [Properties](properties.md) |
| `//tla:eventually`, `//tla:always_eventually`, `//tla:eventually_always`, `//tla:leads_to Q` | rule | properties about the future |
| `//tla:always` | rule | a rule about each step; `tla.Old(x)` is `x` before the step |
| `//tla:constraint` | rule | states where it is false are not explored |
| `//tla:any` | var | start from every value of its type |
| `//tla:ignore` | func | not checked |

`tla-go --explain model.go` prints, as JSON, which variables are state,
which functions are actions, rules or properties, how many argument lists
each action gets, and why anything is skipped.

## Tips

- **Use realistic inputs.** A failure that needs an input no real caller
  sends isn't a real bug. Named constants and `//tla:values` keep inputs
  realistic.
- **Include failures and retries.** Most real bugs happen when something
  fails halfway and is retried: model the failure as an action.
- **Make sure your rule can fail.** Break your code on purpose and check
  that tla-go catches it. A rule never seen failing proves nothing.
- **Keep it small.** Every extra value multiplies the work. Two users and
  three amounts usually find the bug.
- **Keep the state finite.** A counter that only grows never runs out of
  new states. Cap it, as `Deposit` does above, or use `//tla:max_calls` or
  a `//tla:constraint`. Otherwise the search stops at `--max-states` and
  reports that it didn't finish (exit 2).

## Go that tla-go runs

See [Go support](go-support.md) for the full list. In short: ints, floats,
bools, strings, structs, arrays, slices, maps, pointers to structs,
methods, interfaces, generics, control flow (`if`, `for`, `range`, `switch`, type
switches, labels, `defer`), `errors`, `fmt.Sprintf`/`Errorf` with `%w`, the common
`strings`, `strconv`, `slices` and `sort` functions, `sync.Mutex`, function
values and closures, channels, `select`, `go` statements,
`sync.WaitGroup` and timers ([Channels and goroutines](channels.md)). Not
yet: `sync.Cond`, `context`, imports of your own packages.
