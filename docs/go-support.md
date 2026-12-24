# Go support

tla-go has two engines, and they take different amounts of Go.

- The **native engine** (the default) runs the model in an interpreter
  built on `go/types`. It takes most of the Go a state machine needs.
- The **TLA+ translator** (`--engine tlc`, `--emit-tla`, `--frame`) takes
  less. When it can't translate something, it names the line and says what
  it can't take (exit 3 with `--engine tlc`; a warning with `--frame` or
  `--emit-tla`, and the check still runs natively).

When either engine meets Go it can't run, it stops and names the line. It
never guesses. `tla-go --explain` lists what is checked.

## Native engine

| Area | Supported |
| --- | --- |
| Types | `bool`, every integer type (wrapping as Go does, unsigned included), `float32`/`float64`, `string`, structs, arrays, slices, maps, pointers to structs, named types and their constants, interfaces (`error`, `any`, your own, embedded ones), `sync.Mutex` |
| Statements | `if` (with init), `for` (three-clause, condition, infinite), `range` over ints, slices, arrays, strings and maps, `switch` (with init, no tag, `fallthrough`), type switches, type assertions (`x.(T)` and `v, ok := x.(T)`), labels with `break`/`continue`, `return` (named results too), `defer` (any call), `:=`, `=`, `op=`, `++`/`--`, multiple assignment |
| Functions | functions and methods (value and pointer receivers) declared in the model, generic functions and types, variadic helpers, several results, `func init()`; function values: function literals (closures), declared functions and method values used as values, function-typed variables, fields, slice elements and results, calling them, `defer func() {...}()` |
| Builtins | `len`, `cap`, `append`, `delete`, `clear`, `make`, `new`, `copy`, `min`, `max`, `panic`, `recover`, `print`, `println` |
| `strings` | `Contains`, `HasPrefix`, `HasSuffix`, `Index`, `LastIndex`, `IndexByte`, `LastIndexByte`, `Cut`, `Compare`, `ContainsRune`, `ContainsAny`, `ToUpper`, `ToLower`, `TrimSpace`, `Trim`, `TrimPrefix`, `TrimSuffix`, `Repeat`, `Replace`, `ReplaceAll`, `Count`, `EqualFold`, `Split`, `Fields`, `Join` |
| `strconv` | `Itoa`, `Atoi`, `FormatInt`, `Quote` |
| `errors`, `fmt` | `errors.New`, `errors.Is`, `errors.As`, `errors.Unwrap`, error types of your own, `fmt.Errorf` (with `%w`), `fmt.Sprintf`, `Sprint`, `Sprintln`, `Print*` (verbs `%v %s %w %q %d %x %X %o %b %c %U`) |
| `slices`, `sort` | `slices.Contains`, `Index`, `Sort`, `Reverse`, `Max`, `Min`, `SortFunc`, `SortStableFunc`, `IndexFunc`, `ContainsFunc`; `sort.Ints`, `sort.Strings`, `sort.Slice`, `sort.SliceStable` |
| `cmp` | `Compare`, `Less`, `Ordered` |
| `sync` | `Mutex`, `RWMutex` and `WaitGroup`: variables, fields, embedded fields and pointers |
| `tla` | `Yield`, `Assume`, `Old` |

Semantics to know:

- **Slices share their array as in Go**, across steps too: `append` within
  capacity overwrites what another slice shows. Capacity grows as the Go
  runtime grows it. But capacity is not part of a state's identity, and
  neither is `nil` against empty (both print as `nil`): when two ways lead
  to states that differ only there, tla-go goes on from the first.
- **`fmt` prints what Go prints**, `String` and `Error` methods included.
  It stops with `unsupported` where Go prints an address (a pointer inside
  a struct), and at `%T`, `%p` and `%#v`.
- **An interface keeps the type of what it holds**, as in Go. A method call
  runs the held type's method. `UserID(1)` and `OrderID(1)` differ in an
  `any`, also as map keys. A nil pointer in an interface is not a nil
  interface: a trace prints it as `(*T)(nil)`. Calling a method of a nil
  interface, a failed `x.(T)`, comparing two interfaces that hold slices and
  using one as a map key are runtime errors. A trace names the type where
  the value alone does not show it: `int64(3)`, `UserID(1)`.
- **Your own error types** work with `errors.Is` (their `Is` and `Unwrap`
  methods are called) and `errors.As(err, &x)`. An `As` method, an `Unwrap`
  that returns several errors and `errors.Join` are not supported yet.
- **Generics run as the types they are used with.** Constraints, type
  arguments you write or leave out, and methods of generic types work.
  `Pair[int, int]` and `Pair[int, int8]` are two types, also in an
  interface; a trace prints both as `Pair{...}`. A generic function is
  never an action or a rule, since nothing says which types to try: call
  it from one, as in `func PushInt(n int) { push(&stack, n) }`.
- **Aliasing is kept.** Two names for one map or one struct (through a
  pointer) see each other's changes, across steps too.
- **Maps are iterated in key order**, not at random. A bug that needs
  Go's random map order is not found; sort the keys in the code if the
  order matters.
- **Pointers and errors as map keys** are told apart by identity, as in Go,
  on their own, inside a struct or in an interface. They have no order, so
  `range` goes by what they point to, then by when they were added. tla-go
  stops with `unsupported` at a NaN key, and at keys that hold a channel, a
  timer or a lock.
- **Integers wrap** at their type's size, as in Go. Integer division by
  zero is a runtime error.
- **Closures capture variables, not values**, as in Go: a closure and the
  function that made it change the same variable, across steps too (a
  closure kept in a state variable can change a local of a call paused at
  `tla.Yield`). Each iteration of a `for` loop has its own loop variables
  (Go 1.22). Calling a nil function is a runtime error.
- **A panic runs the deferred calls**, and `recover` stops it as in Go:
  only in the function that was deferred, not in one it calls. The changes
  made before the panic stay. A runtime error is recovered as an `error`
  with Go's own text (`runtime error: index out of range [5] with length
  3`). Nothing recovers a fatal error (an unlock of an unlocked mutex) or
  `tla.Assume`. tla-go stops with `unsupported` where the text is not
  certain (that of `panic(nil)` depends on the version of Go), and at the
  runtime's own types (`*runtime.TypeAssertionError`).
- **Sorting with a function is Go's own sort.** `slices.SortFunc`,
  `sort.Slice` and their stable forms run the standard library's code, so
  equal elements end in the same order, and the function is called as
  often, as in the compiled program.
- **A function value prints by name** in a trace: `func double`,
  `func (*Counter).Inc` for a method value, `func literal` for a closure.
  Two states differ when their functions differ, or their closures
  captured different variables or values.

- **Channels, `select`, `go` statements, `sync.WaitGroup` and timers**
  run as Go's runtime and package sync run them, in every order the goroutines can run
  ([Channels and goroutines](channels.md)). Native engine only.

`sync.RWMutex` runs too, with Go's writer preference
([Concurrency](concurrency.md#syncrwmutex)).

Locks and wait groups work as variables, struct fields, embedded fields
and through pointers.

The Go spec leaves one order open: in `n += f()` or `n + f()`, where `f`
changes `n`, tla-go reads `n` first, and the Go compiler usually calls `f`
first. Write `d := f(); n += d` to fix the order. The same goes for
`xs[9] + f()` in a function that recovers: the index may panic before or
after `f` runs.

The native engine is fuzzed against the Go compiler: random programs run
on both, and every variable must agree after every step
([How it works](how-it-works.md#checked-against-the-compiler)).

Not supported yet: `sync.Cond`,
`context`, `time.AfterFunc`, a receive inside an expression, library
functions used as values (`strings.Map(unicode.ToUpper, s)`), method
expressions (`T.M`), action parameters of function type (there is no set
of every function to try), action parameters of interface type without
`//tla:values`, a lock used through an interface (`sync.Locker`),
`goto`, calls to packages other than those listed above (including your
own packages), the rest of `time` beyond the clock and timers (below),
`math/rand`.

## Time

`time.Now`, `Since`, `Until`, `Sleep`, `time.Time` and `time.Duration`
run on a logical clock that tla-go moves: see [Logical time](time.md). The
methods of `Time` and `Duration` are the time package's own. Timers
(`time.After`, `NewTimer`, `NewTicker`) run on the same clock.
`time.Unix`, `time.Date`, `AddDate`, `Format` and `Parse` are not
supported yet. The TLA+ translator takes durations (they are ints) but not
the clock or `time.Time`.

## TLA+ translator

The translator covers what the native engine does, except:

- floating-point numbers, ordering of strings, ranging over a string,
  three-index slices, slices that share an array (they are values there);
  changing a map or slice through a local variable that shares it with
  another one (`m := all; m[k] = v`; a parameter that the function does not
  assign to is fine);
  integers above the largest `int64`;
- pointers, except a method's pointer receiver (translated as an alias of
  the variable it points to);
- `recover`, and `defer`, except `defer mu.Unlock()` in an action's own body;
- `tla.Yield` inside a loop or a switch, or inside a helper (put it in the
  action's own straight-line code or `if` branches);
- `mu.Lock()` inside a loop; labeled `break`/`continue`;
- variadic functions; error values and the `strings`, `strconv`, `fmt`,
  `slices` and `sort` functions;
- function values (closures, functions kept in variables or fields);
- interfaces, type switches and type assertions;
- `func init()`;
- the logical clock and `time.Time` (durations are ints and translate);
- integer overflow (TLA+ integers don't wrap), and constants beyond 32
  bits (TLC's integers are 32 bits).

How Go maps to TLA+: structs are records, slices and arrays are sequences,
maps are functions (`MapGet`, `MapSet`, `MapDel`), integer `/` and `%` are
`GoDiv`/`GoMod` (truncated, as in Go), each helper is an operator, each
loop a `LET RECURSIVE` operator, and each call paused at `tla.Yield` is a
record `[id, act, args, pc, locals]` in the sequence `tasks`.
