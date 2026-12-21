# Checking real code

Three published Go packages, checked with tla-go. Each model copies the
library's code and adds a harness: the inputs to try and the promises from
the library's own documentation, written as rules. The models are in
`testdata/models/real_*.go` and run with every `go test`.

| Code | Model | Inputs | Rules | Verdict |
| --- | --- | --- | --- | --- |
| `path.Clean`, `Split`, `Dir`, `Base` (Go 1.26 standard library) | [real_path_clean.go](../testdata/models/real_path_clean.go) | every path up to 4 characters from `a`, `/`, `.` (121 paths) | idempotent; no trailing slash except `/`; no `//`, `/./`, leading `./` or trailing `/.`; rooted stays rooted; `dir+file == path`; `Dir` has no trailing slash; `Base` is never empty | pass |
| `golang.org/x/mod/semver` v0.44.0 | [real_semver.go](../testdata/models/real_semver.go) | every triple of 14 versions, valid and not (2744 triples) | `Compare` antisymmetric and transitive; equal only with the same `Canonical`; `Max` is an upper bound; `Canonical` is valid, idempotent, keeps the prerelease and drops the build; `Sort` (`slices.SortFunc` with the package's own comparison) orders the triple | pass |
| `github.com/sony/gobreaker` v1.0.0, the state machine of `CircuitBreaker` | [real_gobreaker.go](../testdata/models/real_gobreaker.go) | up to 4 concurrent requests, each succeeding or failing, while the clock moves 1s at a time up to 3 times | at most `MaxRequests` requests in half-open; nothing passes while open; counts of a generation add up; expiry matches the state; mutex free between calls; `OnStateChange` hears only allowed changes | pass (945 states) |

No bug was found in this code. That is the expected result for code this
widely used. To show that the rules can fail, each model was also checked
with one deliberate bug (a mutant):

| Mutant | Found by | Counterexample |
| --- | --- | --- |
| `path.Clean`: `out.w > dotdot` becomes `>=` | crash | `Run([".", "."])`: slice bounds out of range in `lazybuf.string`, at the same line on the compiled code |
| `semver`: a numeric prerelease identifier always sorts first | `Antisymmetric` | `Compare("v1.0.0-a", "v1.0.0-0")` and the reverse are both -1 |
| `gobreaker`: `afterRequest` drops the generation check | `CountsAddUp` ([real_gobreaker_mutant.go](../testdata/models/real_gobreaker_mutant.go)) | a request starts, the closed interval expires, then its failure lands in the counts of the new generation |
| `gobreaker`: half-open no longer refuses beyond `MaxRequests` | `HalfOpenLimited` (with 6 requests, `--max-tasks 3`) | two failures trip the breaker, the timeout passes, three requests get through |

Every counterexample replayed on the compiled code and reached the same
states.

## How the code was brought in

- **Pure functions** (`path`, `semver`): the code is copied unchanged. The
  only exception is one internal helper (`bytealg.LastIndexByteString`),
  rewritten as a loop. The inputs are `//tla:any` state variables, so each
  input is one initial state and every rule is checked on it. A named string
  type with constants (`type Ver string`) picks the interesting values.
- **A state machine with a lock** (`gobreaker`): the whole file is copied
  verbatim, `time.Now()` and `time.Time` included: they run on tla-go's
  [logical clock](time.md), which the checker moves between any two steps,
  and the replay runs the compiled code on the same clock. The settings'
  functions (`readyToTrip`, `isSuccessful`, `onStateChange`) stay function
  fields; the harness fills them with closures, as a user would.
  `Execute` becomes `Request`: `beforeRequest`, then `tla.Yield()` for the
  request itself, then `afterRequest`. Other requests and the clock run
  during that pause.

## What it taught

- **Check pure functions with `//tla:any` inputs, not with an action.** An
  action `Run(input []Tok)` can run again from every state, so N inputs make
  N² transitions. With 19608 inputs that is hours. As initial states, the
  same 19608 inputs take a second.
- **A bounded clock deadlocks.** With `--max-clock-steps`, an open breaker
  whose timeout lies past the last step has no step left. `--check-deadlock` reports
  that, but it is a limit of the harness, not a bug. Check deadlock only
  when every state should have a way out.
- **What it added to tla-go.** The first run needed function values
  (`slices.SortFunc(list, compareVersion)` in semver, the callbacks in
  gobreaker's settings). They now run natively: closures capture variables
  by reference, and the sorts that take a function run Go's own sort. The
  run also added the `strings` functions the code needed: `Cut`,
  `LastIndex`, `IndexByte`, `LastIndexByte`, `Compare`, `ContainsRune` and
  `ContainsAny`.
- **Then logical time.** The first gobreaker model rewrote `time.Time` by
  hand as a tick counter. With the logical clock the library runs as
  written: the same 945 states, and the same two mutants found.
