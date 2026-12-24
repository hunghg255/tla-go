# Parity with tla-py and tla-ts

[tla-py](https://github.com/theexperiencecompany/tla-py) does for Python,
and [tla-ts](https://github.com/aidenybai/tla-ts) for TypeScript, what
tla-go does for Go. This page lists what carries over. Ticked items are
done; unticked ones are the roadmap, most valuable first in each section.

## Checking code

- [x] State, actions and rules read from plain code; an early return means
      the action isn't allowed (it is not a step)
- [x] Values per type: bools, small ints, floats, strings, named constants
      (Go's enums), structs, arrays, slices, maps, pointers to structs;
      `//tla:values` for exact values (tla-py's `Literal`)
- [x] Start from every value of a variable (`//tla:any`, tla-py's typed
      variable without a value)
- [x] Runtime errors fail a check; `--strict-panics` / `--crashes` fail on
      the model's own panics too; `//tla:expected` and `--expect` declare
      the designed ones (tla-py's `@tla.expected`, `--expect`)
- [x] `recover`, with the panic's deferred calls and Go's own error texts
      (tla-py runs Python's `try`/`except`). Native engine only.
- [x] Deadlock checking (`--check-deadlock`)
- [x] Say which functions are checked and why not (`--explain`)
- [x] Methods, value and pointer receivers, aliasing through pointers and
      maps, `func init`
- [x] Concurrency: `tla.Yield` (tla-py's `await`), `sync.Mutex`,
      `--max-tasks`, `//tla:max_calls` (tla-py's `@tla.max_calls`)
- [x] Every counterexample replayed on the compiled code (tla-py's replay
      on the real Python)
- [x] `--replay SCHEDULE` and a `Replay it:` line on every safety violation
- [ ] **Check code in other packages unchanged.** A model that imports
      your package and calls its functions, as tla-py imports app code and
      tla-ts checks `[name].tla.ts` models. Today the function is copied
      into the model. Plan: load the module with `golang.org/x/tools/go/packages`
      and run imported functions in the interpreter, with their package
      variables as state.
- [x] **Goroutines, channels, `select`** scheduled by tla-go (tla-py runs
      `create_task`, `gather`, `TaskGroup`, `Queue`, `Event` on an event
      loop it controls): a `go` statement starts a task, a channel
      operation that can't complete blocks it, as in Go's runtime; every
      ready `select` case is tried (`choosing` in schedules); `//tla:fair`
      on a goroutine's function. Native engine only; no replay. See
      [channels.md](channels.md).
- [x] `sync.WaitGroup` (`Add`, `Done`, `Wait`, `Go`), with Go's panics
      for a negative counter and for reuse before `Wait` returns.
- [x] `sync.RWMutex` (`RLock`, `RUnlock`, `Lock`, `Unlock`, `TryLock`,
      `TryRLock`) with Go's writer preference; replayed on the compiled
      code when no call in the trace is blocked.
- [x] Embedded `sync.Mutex`, `RWMutex` and `WaitGroup`, pointers to them,
      and copies of them as separate locks.
- [ ] `sync.Cond`, `context`.
- [ ] **Fault injection and stand-ins** (tla-py's `tla.environment`,
      `tla.bind`, `tla.state`, `tla.peek`, `--max-faults`): every call on a
      declared interface value may pause and fail before or after it runs.
      Natural in Go through interfaces.
- [x] **Logical time** (tla-py's `tla.clock`, `--max-clock-steps`):
      `time.Now`, `Since`, `Until`, `Sleep` and the methods of `Time` and
      `Duration` on a clock in the state, moved by "time passes" steps
      (`--clock-step`, `--max-clock-steps`, `--fair-clock`); `tick` in
      schedules; the replay runs the compiled code on the same clock.
      gobreaker is now checked verbatim. Native engine only. See
      [time.md](time.md).
- [x] Timers (`time.After`, `NewTimer`, `NewTicker`, `Tick`, `Stop`,
      `Reset`) with Go 1.23 semantics, on the logical clock.
- [ ] `time.AfterFunc`, `context.WithTimeout`. Deterministic `rand` and
      `uuid` (tla-py) are not there either.
- [x] Function values and closures (variables captured by reference,
      per-iteration loop variables), with `slices.SortFunc`, `sort.Slice`
      and their stable forms running Go's own sort. Native engine only.
- [x] Interfaces, type switches and assertions, error types of your own
      with `errors.Is` and `errors.As`. Native engine only.
- [x] Generics: generic functions and types, on both engines.
- [ ] Checks: an exported `func() error` as a rule that must return nil
      (tla-py's checks that only have to run).

## Properties

- [x] `//tla:always` with `tla.Old` (tla-py's `@tla.always`, tla-ts's
      `@always`)
- [x] `//tla:eventually`, `always_eventually`, `eventually_always`,
      `leads_to`
- [x] Fairness: `//tla:fair`, `//tla:strong_fair`, per argument list
- [x] A model with no action and no rule is refused, and an action that never
      changed the state is named (as in tla-py)
- [x] State constraints, with TLC's semantics (a cut state is checked but
      neither kept nor explored)

## TLC and TLA+ specs

- [x] Translate the model to TLA+ and check it with TLC (`--engine tlc`),
      cross-checking the verdict, the rule, the state count and the trace
      length against the native engine; `--no-cross-check`
- [x] Pinned TLC v1.8.0, downloaded and SHA-256 checked, or
      `TLA2TOOLS_JAR`
- [x] Check a plain `Spec.tla` with its `Spec.cfg`; TLC's options pass
      through; several files and globs in one run
- [x] TLC's options on a Go model: passed on, or refused with the reason
- [x] `--frame`, `--emit-tla`
- [ ] Translate more of Go: floats, pointers, `defer` in general,
      `tla.Yield` inside loops and helpers, errors and the `strings`/`fmt`
      functions (tla-py ships a `PyLib.tla` runtime for these).
- [ ] Keep TLC's output between runs, keyed by a hash of the module and
      options (tla-py's `TLA_PY_TLC_CACHE`), and race a parallel TLC
      (`TLA_PY_WORKERS`).
- [ ] `-simulate` on a Go model, with the trace still replayed.
- [ ] TLC as the default engine. tla-go defaults to `native` so that Go
      developers need no Java; tla-py defaults to TLC.

## Proofs, API and tooling

- [x] Go API: `tlago.Check`, `tlago.Run`, `tlago.TLA` (tla-py's
      `compile`/`check`, tla-ts's API)
- [x] Docs for people (`docs/`) and for language models (`docs/llms.txt`),
      agent skills (`skills/tla-go`, `skills/finding-bugs`), prompts
      ([Coding agents](coding-agents.md))
- [x] A playground that runs the checker in the browser (WebAssembly), with
      the trace, the state graph and the TLA+ translation, as tla-ts has.
      The replay needs the Go compiler, so it runs only on your computer.
- [x] The website and the documents in English and Vietnamese (`docs/vi`).
- [x] The interpreter is fuzzed against the Go compiler.
- [x] CI: `go vet`, `gofmt`, tests, and TLC agreement on every model
- [ ] Prove TLA+ modules with TLAPM (`tla-go tlapm Module.tla`; tla-py and
      tla-ts both have it). Low value for Go users; wrap a pinned TLAPM
      if asked.
- [ ] `parse_module`, `parse_config`, `format_value` in the API (they need
      a TLA+ parser in Go, or SANY through Java).
- [ ] A GitHub Action that checks a pull request's models on its base and
      head and comments with what changed (tla-ts's `action.yml`).
- [ ] A statechart of the checked states (tla-ts's `statechart.ts`
      skill): `--dump-graph` to DOT or Mermaid.
- [ ] Releases: tagged versions, a CHANGELOG, a Docker image, a LICENSE
      (to be chosen by the owner), a catalogue of bugs found
      in real Go packages (tla-py's `bugs/`).

Out of scope: TLA+-level features of tla-ts that re-implement TLC (tla-go
uses TLC itself).
