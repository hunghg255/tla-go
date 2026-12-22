# Working on tla-go

tla-go model-checks Go models. `cmd/tla-go` is the command, `tlago.go` the
Go API, `tla/` the package models import, and `internal/` the engine:

| Package | What it does |
| --- | --- |
| `internal/model` | Loads and type-checks a model; classifies variables, actions, rules, properties; reads `//tla:` directives |
| `internal/interp` | The interpreter: values, resumable tasks, canonical state encoding, argument domains, `Start`/`Resume` steps |
| `internal/check` | Breadth-first search, rules, constraints, deadlock, liveness (fair cycles), schedules (`--replay`), trace printing |
| `internal/tlagen` | Translates a model to TLA+ (`TlaGoModel.tla`/`.cfg`) |
| `internal/tlc` | Finds or downloads the pinned TLC jar, runs TLC, parses its verdict |
| `internal/replay` | Runs a trace on the compiled Go code and compares every state |
| `internal/cli` | The command line |
| `site/` | Builds the website from `docs/`, and its playground: `site/playground/` is the checker compiled to WebAssembly (its own module; published by `.github/workflows/pages.yml`) |

## Rules

- **The answer must be right.** Match Go's semantics in the interpreter and
  TLC's semantics in the checker (state counting, constraints, fairness,
  exit codes). When unsure, write a small model and compare: the replay
  compares with the Go compiler, `--engine tlc` with TLC.
- **Never guess.** Go the interpreter or the translator can't run stops the
  check with `unsupported` and names the line. Never silently skip a
  statement or approximate a value.
- **Never add a default that lets a buggy model pass.** No implicit
  fairness, no implicit constraints, no treating a crash as a refusal.
- Every feature gets a model in `testdata/models/` with its verdict in a
  `// want:` line (`pass N`, `invariant Rule`, `action Rule`, `temporal`,
  `deadlock`, `runtime`, `panic`, `unsupported`), optional `// flags:`, and
  `// tlc: skip (reason)` only when the translator can't take it.
- The native engine and TLC must agree on every model that both run:
  `TLA_GO_TLC_TESTS=1 go test ./...` before you push.
- Keep the output TLC-like and stable: users and agents parse it.
- Document every new option or directive in `docs/` (and `docs/llms.txt`),
  translate the change in `docs/vi/` (the site's build fails when the
  headings or the code differ; its other text is in `site/vietnamese.go`),
  and update `docs/parity.md` when you close a gap with tla-py or tla-ts.

## Verifying changes

```bash
gofmt -l . && go vet ./... && go test ./...
```

```bash
TLA_GO_TLC_TESTS=1 go test -count=1 ./...
```

After a change to the interpreter, fuzz it against the Go compiler, and
teach the generator (`internal/replay/fuzz_gen_test.go`) any Go you add:

```bash
TLA_GO_FUZZ=50 TLA_GO_FUZZ_SEED=1000 go test -run Fuzz -timeout 30m ./internal/replay
```

## Style

- Plain, simple Go. No speculative options or abstractions.
- Comments say why, not what. Exported names have doc comments.
- Errors name the model's file and line.
