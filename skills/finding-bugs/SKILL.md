---
name: finding-bugs
description: >
  Scan a Go codebase for bugs with tla-go: list every function, apply the generic properties
  (no crash, round trip, idempotent, output contract, agreement, ordering, every case handled,
  state machine, permission, escaping, time, money, purity, concurrency) over exhaustive
  adversarial inputs, and report only violations that meet the six-point bar. Use for "find bugs
  in X", "scan this repo", "formally verify these functions", or when splitting a scan across
  several agents.
---

# Finding bugs with tla-go

Follow `docs/finding-bugs.md` in the tla-go repo
(https://raw.githubusercontent.com/hunghg255/tla-go/HEAD/docs/finding-bugs.md) exactly. The short
version:

1. `grep -rnE "^func (\([^)]*\) )?[A-Za-z]" --include=*.go --exclude=*_test.go <folder>` lists
   the functions. Check every one, in file order; don't pick the ones you suspect.
2. One model per function, from the template: a verbatim copy of the function (and its helpers),
   called by an action whose parameter is a slice of a named type with about 5 adversarial
   constants. `tla-go --max-len 3` tries every sequence up to 3 long. Add one rule per property
   that applies (P1-P14). P1 (no crash) is free: a Go runtime error always fails the check, and
   `--crashes` reports panics too (declare documented ones with `//tla:expected ErrX`).
3. `tla-go --max-len 3 model.go`. `tla-go --explain model.go` says what tla-go reads and why
   anything is skipped; exit 3 names the Go it can't run.
4. Every 10 functions, make a rule `return false` and confirm tla-go fails it.
5. A violation counts as a bug only when all six hold:
   - tla-go shows it, and the replay on the compiled code agrees;
   - a Go test on the original function reproduces it;
   - a written promise says otherwise (quote it);
   - a real caller can send the input;
   - nobody has reported it;
   - a small fix makes the same model pass (`--replay` the schedule, then the full check).
6. Write each bug as: the bug, the model, what tla-go found (with the `Replay it` line), the Go
   test, the fix.

Never change the code under check, except to test a fix in your own checkout. Never report
anything you didn't run.

## Splitting a scan across agents

Give each folder to one agent, using the prompt in the "Scan a folder for bugs" section of
`docs/coding-agents.md`. Each agent gets its own checkout. Merge the `findings/*.md` files at the
end and remove duplicates.
