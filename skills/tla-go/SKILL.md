---
name: tla-go
description: >
  Model-check Go code with tla-go: find race conditions, lost updates, deadlocks, broken
  invariants, crashes and liveness failures by trying every order of every call. Use to
  "formally verify" Go code, check a state machine or a mutex protocol, look for races, explain a
  tla-go counterexample, or confirm a fix with --replay.
---

# tla-go

Use tla-go to check Go behaviour exhaustively within small bounds. Read the implementation, write
a model, run the checker, and explain each violation with its counterexample.

## Read the docs first

The rules of what tla-go checks change between versions. Before you write or run a model, read
`docs/llms.txt` in the tla-go repo
(https://raw.githubusercontent.com/hunghg255/tla-go/HEAD/docs/llms.txt), and the page for the work
in front of you: `docs/models.md`, `docs/properties.md`, `docs/concurrency.md`,
`docs/go-support.md`, `docs/cli.md`. If the docs and the installed version disagree, trust
`tla-go --help` and the checker's own output.

Install with `go install github.com/hunghg255/tla-go/cmd/tla-go@latest` if `tla-go` is not on
`PATH`.

## Model the code

1. Read the code and tests behind the behaviour. Identify the state, the operations, the initial
   conditions and the promises (doc comments, tests, specs). Follow calls across files when they
   affect the model.
2. Write the model as its own package (for example `checks/<name>/model.go`): package-level
   `var`s for the state, one exported func with no results per operation, one exported
   `func() bool` per promise. Copy the functions under check verbatim (a model can't import your
   packages yet) and note the commit you copied from.
3. Put `tla.Yield()` wherever the real code can be interrupted: I/O, a network or database call,
   a channel operation, between two statements another goroutine can run between. Keep a
   `sync.Mutex` where the code has one. Each concurrent request is a call of an action; cap them
   with `//tla:max_calls N`.
4. Choose small bounds: named types with 2-3 constants for ids and kinds, `//tla:values` for the
   numbers that matter (boundaries such as 99, 100, 101), `--max-len` for collections. Include the
   failures and retries relevant to the behaviour as actions. Say what the model leaves out.
5. Separate safety rules (exported `func() bool`, `//tla:always` with `tla.Old`) from properties
   about the future (`//tla:eventually`, `//tla:leads_to`), which need fairness.

Run `tla-go --explain model.go` to see what tla-go reads as state, actions and rules, and why
anything is skipped.

## Rules for an honest check

- Never weaken a rule, narrow an input or add a `//tla:constraint` to make a run pass. Change a
  rule only when the requirements justify it, and say so.
- Add `//tla:fair` / `//tla:strong_fair` only where the real system guarantees the call (a retry
  loop, a scheduler). A user who may never click is not fair.
- A constraint limits the search; it is not a property. Say what each one leaves out.
- Keep the state finite. Bounds on inputs don't bound what actions compute: cap counters.
- Exit 2 (incomplete search), exit 3 (unsupported Go) or a load error is not a pass.
- Break each rule once on purpose and see it fail before trusting a pass.

## Run and investigate

```bash
tla-go checks/<name>/model.go
```

```bash
tla-go --check-deadlock --crashes checks/<name>/model.go
```

```bash
tla-go --engine tlc checks/<name>/model.go
```

The second form also reports deadlocks and every panic; the third cross-checks with TLC (needs
Java). Keep the output and the exit status.

For each violation, read the whole trace. Map each `State n: <Call(args) [task k]>` back to the
code; `resumes` means a call carried on after `tla.Yield`, lines in parentheses are calls in
flight. For a liveness failure, explain the loop (`Back to state k`) or the stuttering that
prevents progress. Check the `Replayed on the compiled Go code` line: it confirms the trace is
real Go behaviour. Then reproduce the bug on the original code with a Go test (goroutines, or the
same calls in sequence), and decide whether the defect is in the code or in the model.

If fixing the code is in scope: add the Go test, fix the cause, run
`tla-go model.go --replay '<schedule from the Replay it line>'` (it should now run to its end with
no error), then the full check, then the project's tests. Preserve the failing rule.

## Report

Report the files checked, the rules and properties, the bounds (`--int-range`, `--strings`,
`--max-len`, `--max-tasks`, `//tla:values`, `//tla:max_calls`), the assumptions and what the model
leaves out, and the state counts. For each violation give the command, the numbered steps, the
`Replay it` line and the replay verdict. A pass applies to the model and its bounds, not to all
inputs.
