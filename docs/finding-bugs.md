# Finding bugs

This page is a method for finding real bugs in a Go codebase with tla-go,
by hand or with a team of coding agents. The steps are simple enough for a
small model to follow and still produce results you can trust.

## The idea

Don't guess where the bugs are. List every function. For each one, write a
few general rules ("a round trip gives back the input", "it never crashes
on text") and let tla-go try every short input built from values that tend
to break code. tla-go prints the shortest input that breaks a rule.

For stateful code (a cache, a queue, a state machine, anything with a
mutex), model the operations as actions and the interleavings with
`tla.Yield`; see [Concurrency](concurrency.md).

## The commands

```bash
go install github.com/hunghg255/tla-go/cmd/tla-go@latest
```

```bash
grep -rnE "^func (\([^)]*\) )?[A-Za-z]" --include=*.go --exclude=*_test.go ./internal > inventory.md
```

```bash
tla-go --max-len 3 checks/<function>/model.go
```

```bash
tla-go --explain checks/<function>/model.go
```

The first command installs tla-go, the second lists every function, the
third checks one model (`--max-len 3` tries every input up to 3 values
long), and the last says what tla-go reads in a model and why anything is
skipped.

## The template

A model can't import your packages yet, so each model holds a verbatim
copy of the function under check (and the helpers it calls), and a harness
that calls it with every short input and records what happened. The
replay runs the copy, not the original, so keep the copy exact and note the
commit you copied it from.

```go
// Slug never crashes, and is idempotent, over every short adversarial input.
// Copied from internal/text/slug.go at commit <sha>.
package model

import "strings"

// ---- the function under check, copied verbatim ----

func Slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	parts := strings.Fields(strings.ReplaceAll(s, "-", " "))
	return strings.Join(parts, "-")
}

// ---- the harness ----

type Char string

const (
	A     Char = "a"
	Space Char = " "
	Dash  Char = "-"
	Upper Char = "B"
	Tab   Char = "\t"
)

var given, result string
var ran bool

func Run(chars []Char) {
	s := ""
	for _, c := range chars {
		s += string(c)
	}
	given, result, ran = s, Slug(s), true
}

// P3: idempotent.
func Idempotent() bool {
	return !ran || Slug(result) == result
}

// P4: output contract: no leading, trailing or double dash.
func Clean() bool {
	return !ran || !(strings.HasPrefix(result, "-") || strings.HasSuffix(result, "-") || strings.Contains(result, "--"))
}
```

`Run(chars []Char)` with 5 constants and `--max-len 3` tries every string
of up to 3 characters: 156 inputs. This model passes with 157 distinct
states. P1 (no crash) needs no rule: a Go runtime error always fails the
check, and `--crashes` reports the function's own panics too (declare the
documented ones with `//tla:expected ErrX`).

`Run` can run again from every state, so N inputs make N² transitions.
That is fine for a few hundred inputs. For thousands, make the input a
`//tla:any` state variable instead (`//tla:any` then `var chars []Char`, and
the rules compute the result from it). Then each input is one initial
state and nothing runs twice: 19608 version strings take a second instead
of hours ([real-code.md](real-code.md)).

### Inputs worth trying

| Kind | Values |
| --- | --- |
| Strings | Join a slice of a named string type with about 5 constants. Use several models for a bigger alphabet. Always useful: `" "`, `"\t"`, `"\n"`, `"\\"`, `"/"`, `"."`, `"%"`, `"'"`, `"\""`, `"é"`, `"\ufeff"`, `"\x00"` |
| Syntax | Add the characters the function treats specially. Markdown: `` * _ ` [ ] ``. HTML: `< > & "`. URLs: `/ ? # % & =`. Cron: `* / , -`. JSON: `{ } " \` |
| Ints | `//tla:values n -1, 0, 1, 2, 59, 60, 99, 100, 1000, 1024, 1<<31, 1<<53` and the type's edges (`math.MaxInt32` written as a constant) |
| Records | A struct parameter: tla-go builds every combination of its fields. Give each field a named type with constants to keep it small |
| Two users | Keep two user ids as constants of a named type for permission checks |

## The properties to check

A property here is a general rule that fits many functions. Apply every
one that fits.

| | Property | Applies to | Rule |
| --- | --- | --- | --- |
| P1 | No crash | everything | no runtime error; only documented panics or errors |
| P2 | Round trip | Marshal/Unmarshal, Encode/Decode, Format/Parse, String/Parse | `back(forth(x)) == x` |
| P3 | Idempotent | Normalize, Clean, Trim, Sanitize, Canonicalize, Truncate | `f(f(x)) == f(x)` |
| P4 | Output contract | anything whose result is documented or typed | the stated condition: max length, allowed characters, sorted, unique, valid syntax, `err != nil` exactly when documented |
| P5 | Agreement | two implementations of one thing: fast path and slow path, old and new, two copies of a rule | `a(x) == b(x)` |
| P6 | Ordering | limits, tiers, prices, priorities, dates | a bigger input never gives a smaller answer where it shouldn't |
| P7 | Every case handled | every `switch` on an enum, status, role or kind | each constant gets an intended answer (no silent `default`) |
| P8 | State machine | status fields | only the allowed transitions; nothing leaves a terminal state |
| P9 | Permission | anything that takes a user and returns or changes data | user B never reads or changes user A's data |
| P10 | Escaping | anything that builds HTML, SQL, URLs, shell, Markdown or prompts | the user's text comes back as text, never as markup |
| P11 | Time | dates, durations, recurrence, cron | month ends, leap days and zone changes are right (model the date as ints) |
| P12 | Money | prices, credits, counts, percentages | exact sums; never below zero or over the cap; shown equals charged |
| P13 | Purity | anything that looks pure | the same output twice; the input slice or map isn't changed |
| P14 | Concurrency | anything that takes a mutex, or reads then writes shared state | the invariant holds in every interleaving (`tla.Yield` where the real code can be interrupted) |

## Order of work

1. List every function in the folder you are scanning.
2. For each function, write down which properties apply. A function that
   only calls a database or an API is "skip: I/O only".
3. Write one model with a rule for every property that applies, and run
   it.
4. A pass with fewer than about 20 distinct states proves little. Widen
   the inputs.
5. Every 10 functions, break a rule on purpose (`return false`) and
   confirm tla-go reports it. A setup that can't fail proves nothing.
6. Spend at most 15 minutes on one function, then move on and write down
   why you stopped.

## When a broken rule is a real bug

A broken rule counts as a bug only when all six of these hold:

1. tla-go's output shows the input and the wrong result, and the replay
   line says the compiled code reaches the same state.
2. Calling the original function (not the copy) with that input, in a Go
   test, gives the same wrong result.
3. Something states the right behaviour: a doc comment, a test, a doc
   page, a spec or RFC, the type, or the function's own inverse. Quote it.
4. A real caller can pass that input, through user text, an API, stored
   data or another service.
5. Nobody has reported it yet: search the issues and the changelog.
6. A small fix makes the same model pass (`tla-go model.go --replay
   '<schedule>'` passes, then the full check).

Otherwise, record it as rejected, with the reason. Zero bugs is a valid
result; a weak report is not.

## How to write up a bug

One page per bug, in this order:

1. **The bug**: what a user does and what they get, and the version or
   commit you checked.
2. **The model**: the model file, verbatim.
3. **What tla-go found**: tla-go's output, verbatim, with the `Replay it`
   line.
4. **A Go test** that reproduces it on the original code.
5. **The fix**: the patch and its size (`+N −M`). After the fix, the same
   model finds no violation.

## Scanning with several agents

Split the work by folder: one agent per folder, and never two agents on the
same folder. Give each agent the prompt in
[Coding agents](coding-agents.md#scan-a-folder-for-bugs), changing only the
folder and its name. Each agent works in its own checkout, so a temporary
fix it tests never touches anyone else's files. When every agent has
finished, merge the `findings/*.md` files and remove duplicates.
