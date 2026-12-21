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
| Types | `bool`, every integer type (wrapping as Go does, unsigned included), `float32`/`float64`, `string`, structs, arrays, slices, maps, pointers to structs, named types and their constants, `error`, `sync.Mutex` |
| Statements | `if` (with init), `for` (three-clause, condition, infinite), `range` over ints, slices, arrays, strings and maps, `switch` (with init, no tag, `fallthrough`), labels with `break`/`continue`, `return` (named results too), `defer` (any call), `:=`, `=`, `op=`, `++`/`--`, multiple assignment |
| Functions | functions and methods (value and pointer receivers) declared in the model, variadic helpers, several results, `func init()` |
| Builtins | `len`, `cap`, `append`, `delete`, `clear`, `make`, `new`, `copy`, `min`, `max`, `panic`, `print`, `println` |
| `strings` | `Contains`, `HasPrefix`, `HasSuffix`, `Index`, `LastIndex`, `IndexByte`, `LastIndexByte`, `Cut`, `Compare`, `ContainsRune`, `ContainsAny`, `ToUpper`, `ToLower`, `TrimSpace`, `Trim`, `TrimPrefix`, `TrimSuffix`, `Repeat`, `Replace`, `ReplaceAll`, `Count`, `EqualFold`, `Split`, `Fields`, `Join` |
| `strconv` | `Itoa`, `Atoi`, `FormatInt`, `Quote` |
| `errors`, `fmt` | `errors.New`, `errors.Is`, `errors.Unwrap`, `fmt.Errorf` (with `%w`), `fmt.Sprintf`, `Sprint`, `Sprintln`, `Print*` (verbs `%v %s %w %q %d %x %X %o %b %c %U`) |
| `slices`, `sort` | `slices.Contains`, `Index`, `Sort`, `Reverse`, `Max`, `Min`; `sort.Ints`, `sort.Strings` |
| `sync` | `Mutex.Lock`, `Unlock`, `TryLock` on package-level mutexes and mutex fields |
| `tla` | `Yield`, `Assume`, `Old` |

Semantics to know:

- **Slices are values in the state.** Two states that differ only in a
  slice's capacity or backing array are one state; an empty slice is the
  same as `nil` and prints as `nil`. Within one step, slices share their
  backing array exactly as in Go (`append` within capacity included).
- **Aliasing is kept.** Two names for one map or one struct (through a
  pointer) see each other's changes, across steps too.
- **Maps are iterated in key order**, not at random. A bug that needs
  Go's random map order is not found; sort the keys in the code if the
  order matters.
- **Integers wrap** at their type's size, as in Go. Integer division by
  zero is a runtime error.

Not supported yet: goroutines (`go`), channels, `select`, closures and
function values, method values, interfaces other than `error` (and type
switches and assertions), generics (generic functions are skipped),
`goto`, calls to packages other than those listed above (including your
own packages), `sync.WaitGroup`, `sync.RWMutex`, `time`, `math/rand`.

## TLA+ translator

The translator covers what the native engine does, except:

- floating-point numbers, ordering of strings, ranging over a string,
  three-index slices;
- pointers, except a method's pointer receiver (translated as an alias of
  the variable it points to);
- `defer`, except `defer mu.Unlock()` in an action's own body;
- `tla.Yield` inside a loop or a switch, or inside a helper (put it in the
  action's own straight-line code or `if` branches);
- `mu.Lock()` inside a loop; labeled `break`/`continue`;
- variadic functions; error values and the `strings`, `strconv`, `fmt`,
  `slices` and `sort` functions;
- `func init()`;
- integer overflow (TLA+ integers don't wrap).

How Go maps to TLA+: structs are records, slices and arrays are sequences,
maps are functions (`MapGet`, `MapSet`, `MapDel`), integer `/` and `%` are
`GoDiv`/`GoMod` (truncated, as in Go), each helper is an operator, each
loop a `LET RECURSIVE` operator, and each call paused at `tla.Yield` is a
record `[id, act, args, pc, locals]` in the sequence `tasks`.
