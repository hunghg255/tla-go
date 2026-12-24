package replay

import (
	"fmt"
	"math/rand"
	"regexp"
	"strings"
)

// The fuzzer's generator writes random, well-typed Go that tla-go says it
// supports. It stays away from what Go itself leaves open, so that a
// difference is always a bug:
//
//   - a call that changes variables is a statement of its own, since the
//     order of a call and a variable read in one expression is not fixed
//     (fx, which only logs that it ran, may be anywhere: calls are ordered);
//   - the body of a range over a map does not depend on the order;
//   - a case that recovers from panics logs nothing in an expression: Go may
//     run fx(1) before or after the index in xs[9] + fx(1) panics;
//   - a float is not converted to an integer it may not fit.
const fuzzPrelude = `package m

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/hunghg255/tla-go/tla"
)

type S struct {
	A int
	B uint8
	C [2]int
	D string
	E []int
}

type K struct {
	X int
	Y string
}

type Node struct {
	V    int
	Next *Node
	K
}

type Level int8

const (
	Low Level = iota
	Mid
	High
)

func (l Level) String() string { return "level" + strconv.Itoa(int(l)) }

type Ref struct {
	P *S
	N int
}

func (s S) Sum(n int) int     { s.A += n; s.C[0]++; return s.A + s.C[0] + s.C[1] }
func (s *S) Add(n int) int    { s.A += n; s.C[n&1]++; return s.A }
func (k K) Key() string       { return k.Y + strconv.Itoa(k.X) }
func (k *K) Bump(by int)      { k.X += by; k.Y += "k"; k.Y = clip(k.Y) }
func (n *Node) Push(v int) *Node { return &Node{V: v, Next: n, K: K{X: v}} }

// what the interfaces hold
type (
	Summer interface{ Sum(n int) int }
	Adder  interface {
		Summer
		Add(n int) int
	}
	Keyer interface{ Key() string }
	Box   struct {
		Summer
		Tag any
	}
	ErrK struct{ K }
	ErrP struct {
		N   int
		Err error
	}
)

func (e ErrK) Error() string  { return "errk " + e.Key() }
func (e *ErrP) Error() string { return "errp " + strconv.Itoa(e.N) }
func (e *ErrP) Unwrap() error { return e.Err }
func (l Level) Sum(n int) int { return int(l) + n }

// generic types and functions
type (
	Number interface{ ~int | ~int8 | ~uint8 | ~int64 }
	St[T any] struct {
		Xs []T
		N  int
	}
	Two[A comparable, B any] struct {
		A A
		B B
	}
	List[T any] struct {
		V    T
		Next *List[T]
	}
	Has[T any] interface{ Get() T }
)

func (s *St[T]) Push(x T) int {
	if len(s.Xs) < 6 {
		s.Xs = append(s.Xs, x)
	}
	s.N++
	return s.N
}
func (s *St[T]) Pop() (x T, ok bool) {
	if len(s.Xs) == 0 {
		return
	}
	x, s.Xs = s.Xs[len(s.Xs)-1], s.Xs[:len(s.Xs)-1]
	return x, true
}
func (s St[T]) Len() int                   { s.N++; return len(s.Xs) + s.N }
func (s St[T]) Each(f func(int, T))        { for i, x := range s.Xs { f(i, x) } }
func (t Two[A, B]) Get() B                 { return t.B }
func (t Two[A, B]) Is(a A) bool            { return t.A == a }
func (l *List[T]) Add(v T) *List[T]        { return &List[T]{v, l} }
func apply[T, U any](xs []T, f func(T) U) []U {
	var out []U
	for _, x := range xs {
		out = append(out, f(x))
	}
	return out
}
func fold[S ~[]E, E, A any](xs S, a A, f func(A, E) A) A {
	for _, x := range xs {
		a = f(a, x)
	}
	return a
}
func total[T Number](xs ...T) (t T) {
	for _, x := range xs {
		t = t*3 + x
	}
	return t - T(len(xs))/2
}
func larger[T int | string | Level | float64](a, b T) T {
	if a > b {
		return a
	}
	return b
}
func zero[T any]() (z T) { return }
func same[T comparable](a, b T) bool { return a == b }
func as[T any](x any) (T, bool) { t, ok := x.(T); return t, ok }
func holds[T any](x any) string {
	type local struct{ X T }
	var l any = local{}
	switch x := x.(type) {
	case T:
		return "yes " + kind(x)
	case []T, Two[int, T], St[T]:
		return "in"
	case Has[T]:
		return "has " + kind(x.Get())
	}
	if _, ok := l.(local); !ok || l != any(local{}) && kind(zero[T]()) != "ref" {
		return "bad"
	}
	return "no"
}
func twice[T any](f func(T) T) func(T) T { return func(x T) T { return f(f(x)) } }

func kind(x any) string {
	switch v := x.(type) {
	case Two[string, int]:
		return "two " + v.A
	case Two[int8, Level]:
		return "two level " + v.B.String()
	case St[int]:
		return "stack " + strconv.Itoa(v.Len())
	case nil:
		return "nil"
	case int, int8:
		return fmt.Sprint("int ", v)
	case Adder:
		if s, ok := v.(*S); ok && s == nil {
			return "nil S"
		}
		return "adder " + strconv.Itoa(v.Sum(1)+v.Add(1))
	case Summer:
		if b, ok := v.(Box); ok && b.Summer == nil {
			return "empty box"
		}
		return "summer"
	case error:
		return "error " + v.Error()
	case Keyer:
		return "keyer"
	case []int:
		return "ints " + strconv.Itoa(len(v))
	case string:
		return v
	case map[string]int, map[any]int, func(int) int:
		return "ref"
	}
	return "other"
}

var errBase = errors.New("base")

var (
	gi, gj = 3, -2
	gi8    int8    = 100
	gu8    uint8   = 250
	gi32   int32   = -2147483640
	gu32   uint32  = 4000000000
	gi64   int64   = 9223372036854775800
	gu64   uint64  = 1 << 63
	gf     float64 = 1.5
	gf32   float32 = 0.1
	gs             = "héa"
	gt             = "ab"
	gb             = true
	gl             = Mid
	gst            = S{A: 1, B: 2, C: [2]int{3, 4}, D: "d", E: []int{5}}
	gp             = &gst
	gq     *S
	gsl            = []int{4, 1, 3, 2}
	gsm            = gsl[1:3]
	garr           = [3]int{7, 8, 9}
	gm             = map[string]int{"a": 1, "b": 2}
	gms            = map[K]S{{1, "x"}: {A: 5}}
	gml            = map[int][]int{1: {1, 2}}
	gmp            = map[*S]int{gp: 1, {A: 9}: 2, {A: 9}: 3}
	gmr            = map[Ref]int{{gp, 1}: 1}
	gme            = map[error]int{errBase: 1}
	gmn    map[string]int
	gss            = []S{{A: 1}, {A: 2, D: "z"}}
	gstr           = []string{"q", "p"}
	gn             = &Node{V: 1, Next: &Node{V: 2}}
	gk             = K{4, "y"}
	gfn    func(int) int
	gerr   error
	gmat           = [2][2]int{{1, 2}, {3, 4}}
	ga     any
	gsu    Summer         = gst
	gke    Keyer          = gn
	gas                   = []any{1, "x", gp, nil, Mid}
	gma                   = map[any]int{1: 1, int8(1): 2, "x": 3, Mid: 4, gp: 5}
	gbx                   = Box{gp, 1}
	gsi  St[int]
	gsp                   = &St[Two[string, int]]{N: 2}
	gtw                   = Two[string, int]{"a", 1}
	gli  *List[int8]
	ghs  Has[int]         = gtw
	gmt                   = map[Two[int8, Level]]int{{1, Mid}: 1}
	log    []string
)

func fx(n int) int { show("fx" + strconv.Itoa(n)); return n }

func quiet(n int) int { return n }

func show(s string) {
	if len(log) < 60 {
		log = append(log, clip(s))
	}
}

func clip(s string) string {
	if len(s) > 40 {
		return s[:40]
	}
	return s
}

func garr2(x int) [2]int { return [2]int{x, x + 1} }

func pair(a, b int) (int, int) { return b, a }

func sum(xs ...int) (t int) {
	for _, x := range xs {
		t += x
	}
	return
}
`

// what the prelude's imports are used for, whatever the cases use
const fuzzKeep = `
func keep() {
	_ = fmt.Sprint(errors.New(""), slices.Contains(gsl, 1), strings.ToUpper(""))
	sort.Ints(gsl)
	tla.Yield()
}
`

type fvar struct {
	name, typ string
	fixed     bool // a loop variable: not assigned, so that loops end
}

type fuzzer struct {
	r        *rand.Rand
	vars     []fvar
	n        int // names used
	prefix   string
	action   bool     // the body is an action's own: it may yield
	loops    []string // the labels of the enclosing loops
	calm     int      // no yield, return or panic: inside a closure or a map range
	depth    int      // statement nesting
	result   string   // the enclosing function's result type
	muts     []string // the case's helpers that change variables
	named    bool     // the result is named "res"
	recovers bool     // the case has a recover
	params   bool     // the enclosing function has type parameters T and U
}

var fuzzGlobals = []fvar{
	{name: "gi", typ: "int"}, {name: "gj", typ: "int"}, {name: "gi8", typ: "int8"}, {name: "gu8", typ: "uint8"},
	{name: "gi32", typ: "int32"}, {name: "gu32", typ: "uint32"}, {name: "gi64", typ: "int64"}, {name: "gu64", typ: "uint64"},
	{name: "gf", typ: "float64"}, {name: "gf32", typ: "float32"}, {name: "gs", typ: "string"}, {name: "gt", typ: "string"}, {name: "gb", typ: "bool"},
	{name: "gl", typ: "Level"}, {name: "gst", typ: "S"}, {name: "gp", typ: "*S"}, {name: "gq", typ: "*S"},
	{name: "gsl", typ: "[]int"}, {name: "gsm", typ: "[]int"}, {name: "garr", typ: "[3]int"},
	{name: "gm", typ: "map[string]int"}, {name: "gmn", typ: "map[string]int"}, {name: "gms", typ: "map[K]S"},
	{name: "gml", typ: "map[int][]int"}, {name: "gmp", typ: "map[*S]int"}, {name: "gmr", typ: "map[Ref]int"}, {name: "gme", typ: "map[error]int"}, {name: "gss", typ: "[]S"}, {name: "gstr", typ: "[]string"},
	{name: "gn", typ: "*Node"}, {name: "gk", typ: "K"}, {name: "gfn", typ: "func(int) int"}, {name: "gerr", typ: "error"},
	{name: "gmat", typ: "[2][2]int"}, {name: "ga", typ: "any"}, {name: "ga", typ: "any"}, {name: "gsu", typ: "Summer"}, {name: "gke", typ: "Keyer"},
	{name: "gas", typ: "[]any"}, {name: "gma", typ: "map[any]int"}, {name: "gbx", typ: "Box"},
	{name: "gsi", typ: "St[int]"}, {name: "gtw", typ: "Two[string, int]"}, {name: "ghs", typ: "Has[int]"},
	{name: "gmt", typ: "map[Two[int8, Level]]int"}, {name: "gli", typ: "*List[int8]"},
}

var intTypes = []string{"int", "int", "int", "int", "int8", "uint8", "int32", "uint32", "int64", "uint64", "Level"}

func isIntType(t string) bool {
	for _, x := range intTypes {
		if x == t {
			return true
		}
	}
	return false
}

func (g *fuzzer) pick(xs ...string) string { return xs[g.r.Intn(len(xs))] }
func (g *fuzzer) one(n int) bool           { return g.r.Intn(n) == 0 }
func (g *fuzzer) fresh() string            { g.n++; return fmt.Sprintf("v%d", g.n) }

func (g *fuzzer) f(format string, a ...any) string { return fmt.Sprintf(format, a...) }

// variable returns a variable of type t, or "" if none is in scope.
func (g *fuzzer) variable(t string, assign bool) string {
	var local, all []string
	for i, v := range g.vars {
		if v.typ == t && !(assign && v.fixed) {
			all = append(all, v.name)
			if i >= len(fuzzGlobals) {
				local = append(local, v.name)
			}
		}
	}
	if len(local) > 0 && !g.one(3) {
		return g.pick(local...)
	}
	if len(all) == 0 {
		return ""
	}
	return g.pick(all...)
}

func (g *fuzzer) anyType() string {
	return g.pick("int", "int", "int", "int8", "uint8", "int32", "uint32", "int64", "uint64", "float64", "float32", "string", "string",
		"bool", "Level", "S", "*S", "[]int", "[]int", "[3]int", "map[string]int", "map[K]S", "map[int][]int", "[]S",
		"map[*S]int", "map[Ref]int", "map[error]int", "[]string", "*Node", "K", "func(int) int", "error", "[2][2]int",
		"any", "any", "Summer", "Keyer", "[]any", "map[any]int", "Box",
		"St[int]", "Two[string, int]", "Has[int]", "map[Two[int8, Level]]int", "*List[int8]")
}

// ifaces are the interfaces, with types that can go into them.
var ifaces = map[string][]string{
	"any": {"int", "int", "int8", "string", "bool", "Level", "S", "*S", "*Node", "K", "[]int", "[3]int", "error", "func(int) int",
		"map[string]int", "Summer", "Keyer", "Box", "float64", "[]any", "Two[string, int]", "Two[int8, Level]", "St[int]"},
	"Has[int]": {"Two[string, int]"},
	"Summer":   {"S", "*S", "Level", "Box", "Adder"},
	"Keyer":    {"K", "*K", "*Node"},
}

// concrete is a value that goes into an interface of type t.
func (g *fuzzer) concrete(t string, d int) string {
	from := g.pick(ifaces[t]...)
	switch x := g.expr(from, d-1); {
	case x == "nil", from == "func(int) int", from == "*K":
		return g.f("(%s)(%s)", from, x)
	default:
		return x
	}
}

// anyKey is a key of a map[any]int. Now and then it has no hash. It has no
// float: a NaN key is not supported.
func (g *fuzzer) anyKey(d int) string {
	if g.one(40) {
		return g.expr("[]int", d-1)
	}
	return g.expr(g.pick("int", "int", "int8", "string", "Level", "*S", "K", "bool", "[3]int"), d-1)
}

// index is a small index, now and then one that is out of range.
func (g *fuzzer) index(n, d int) string {
	switch {
	case g.one(25):
		return g.expr("int", d-1)
	case g.one(3):
		return g.f("%s&%d", g.expr("int", d-1), 1)
	case g.one(6):
		return g.f("fx(%d)", g.r.Intn(n))
	}
	return g.f("%d", g.r.Intn(n))
}

func (g *fuzzer) key(d int) string { return g.pick(`"a"`, `"b"`, `"c"`, "gt", g.expr("string", d-1)) }

// pointerKey is a key of a map whose keys Go tells apart by address.
func (g *fuzzer) pointerKey(t string) string {
	switch t {
	case "map[*S]int":
		return g.expr("*S", 1)
	case "map[Ref]int":
		return g.f("Ref{%s, %d}", g.expr("*S", 1), g.r.Intn(2))
	}
	return g.expr("error", 1)
}

func (g *fuzzer) pointerMap() string { return g.pick("map[*S]int", "map[Ref]int", "map[error]int") }

func (g *fuzzer) expr(t string, d int) string {
	if v := g.variable(t, false); v != "" && (d <= 0 || g.one(3)) {
		return v
	}
	if isIntType(t) {
		return g.intExpr(t, d)
	}
	leaf := d <= 0
	switch t {
	case "float32", "float64":
		if leaf || g.one(4) {
			return g.f("%s(%s)", t, g.pick("0.5", "2.0", "1e21", "-3.25", "1e-7", "100000.0", "0.1"))
		}
		switch g.r.Intn(4) {
		case 0:
			return g.f("%s(%s)", t, g.expr(g.pick(append([]string{"float32", "float64"}, intTypes...)...), d-1))
		case 1:
			return g.f("-%s", paren(g.expr(t, d-1)))
		case 2:
			return g.f("%s(%s, %s)", g.pick("min", "max"), g.expr(t, d-1), g.expr(t, d-1))
		}
		return g.f("(%s %s %s)", g.expr(t, d-1), g.pick("+", "-", "*", "/"), g.expr(t, d-1))
	case "string":
		return g.stringExpr(d)
	case "bool":
		return g.boolExpr(d)
	case "S":
		if leaf || g.one(3) {
			return g.f("S{A: %s, D: %s}", g.expr("int", d-1), g.expr("string", d-1))
		}
		return g.pick(g.f("gss[%s]", g.index(2, d)), g.f("*%s", g.expr("*S", d-1)), g.f("gms[%s]", g.expr("K", d-1)),
			g.f("S{%s, %s, [2]int{%s}, %s, %s}", g.expr("int", d-1), g.expr("uint8", d-1), g.expr("int", d-1), g.expr("string", d-1), g.expr("[]int", d-1)))
	case "*S":
		if g.one(12) {
			return "nil"
		}
		return g.pick("&gst", "&gst", "gp", g.f("&S{A: %s}", g.expr("int", d-1)), "new(S)", g.f("&gss[%d]", g.r.Intn(2)))
	case "K":
		return g.pick(g.f("K{%s, %s}", g.expr("int", d-1), g.expr("string", d-1)), g.f("K{Y: %s}", g.expr("string", d-1)), "gk", "gn.K")
	case "any", "Summer", "Keyer":
		if g.one(12) {
			return g.f("%s(nil)", t)
		}
		if t == "any" && g.one(4) {
			return g.f("gas[%s]", g.index(3, d))
		}
		return g.f("%s(%s)", t, g.concrete(t, d))
	case "Has[int]":
		if g.one(12) {
			return "Has[int](nil)"
		}
		return g.f("Has[int](%s)", g.concrete(t, d))
	case "Two[string, int]":
		return g.pick("gtw", g.f("Two[string, int]{%s, %s}", g.expr("string", d-1), g.expr("int", d-1)), g.f("Two[string, int]{B: %s}", g.expr("int", d-1)))
	case "Two[int8, Level]":
		return g.f("Two[int8, Level]{%s, %s}", g.expr("int8", d-1), g.expr("Level", d-1))
	case "St[int]":
		return g.pick("gsi", g.f("St[int]{Xs: %s}", g.expr("[]int", d-1)), "zero[St[int]]()")
	case "*List[int8]":
		return g.pick("gli", "nil", g.f("&List[int8]{V: %s}", g.expr("int8", d-1)), g.f("(&List[int8]{}).Add(%s)", g.expr("int8", d-1)))
	case "map[Two[int8, Level]]int":
		return g.pick("gmt", g.f("map[Two[int8, Level]]int{%s: %s}", g.expr("Two[int8, Level]", d-1), g.expr("int", d-1)))
	case "Adder":
		return g.f("Adder(%s)", g.expr("*S", d-1))
	case "*K":
		return g.pick("&gk", "&gn.K")
	case "Box":
		return g.pick("gbx", g.f("Box{%s, %s}", g.concrete("Summer", d), g.concrete("any", d)))
	case "[]any":
		return g.pick("gas", g.f("[]any{%s, %s}", g.concrete("any", d), g.concrete("any", d)), "append([]any(nil), gas...)")
	case "map[any]int":
		return g.pick("gma", g.f("map[any]int{%s: %s}", g.anyKey(d), g.expr("int", d-1)))
	case "*Node":
		return g.pick("gn", "gn.Next", "gn", g.f("&Node{V: %s, Next: gn}", g.expr("int", d-1)), g.f("gn.Push(%s)", g.expr("int", d-1)))
	case "[]int":
		if leaf {
			return g.pick("nil", "[]int{}", "[]int{1, 2, 3}", "gsl")
		}
		x := g.variable("[]int", false)
		return g.pick(
			g.f("[]int{%s, %s}", g.expr("int", d-1), g.expr("int", d-1)),
			g.f("[]int{2: %s, 0: %s}", g.expr("int", d-1), g.expr("int", d-1)),
			g.f("%s[%d:]", x, g.r.Intn(2)), g.f("%s[:%d]", x, g.r.Intn(3)), g.f("%s[%d:%d]", x, g.r.Intn(2), 1+g.r.Intn(3)),
			g.f("%s[%d:%d:%d]", x, g.r.Intn(2), 1+g.r.Intn(2), 2+g.r.Intn(2)),
			g.f("make([]int, %d, %d)", g.r.Intn(3), 2+g.r.Intn(4)),
			g.f("append([]int(nil), %s...)", x), g.f("apply(%s, %s)", x, `func(x int) int { return x ^ 5 }`), g.f("apply[uint8, int]([]byte(%s), func(b uint8) int { return int(b) })", g.expr("string", d-1)), g.f("gml[%s]", g.expr("int", d-1)), "gst.E", "gp.E")
	case "[3]int":
		return g.pick("garr", g.f("[3]int{%s, %s}", g.expr("int", d-1), g.expr("int", d-1)), g.f("[...]int{1, 2: %s}", g.expr("int", d-1)))
	case "[2][2]int":
		return g.pick("gmat", g.f("[2][2]int{{%s}, {1: %s}}", g.expr("int", d-1), g.expr("int", d-1)))
	case "[]S":
		return g.pick("gss", "gss[1:]", g.f("[]S{%s, {B: %s}}", g.expr("S", d-1), g.expr("uint8", d-1)), g.f("append([]S{}, %s)", g.expr("S", d-1)))
	case "[]string":
		return g.pick("gstr", g.f("strings.Split(%s, %s)", g.expr("string", d-1), g.pick(`"a"`, `","`, `""`)),
			g.f("strings.Fields(%s)", g.expr("string", d-1)), g.f("[]string{%s}", g.expr("string", d-1)))
	case "map[string]int":
		return g.pick("gm", "gmn", "make(map[string]int)", g.f("map[string]int{%q: %s}", g.pick("a", "z"), g.expr("int", d-1)))
	case "map[K]S":
		return g.pick("gms", g.f("map[K]S{%s: %s}", g.expr("K", d-1), g.expr("S", d-1)))
	case "map[int][]int":
		return g.pick("gml", g.f("map[int][]int{%s: %s}", g.expr("int", d-1), g.expr("[]int", d-1)))
	case "map[*S]int", "map[Ref]int", "map[error]int":
		return g.pick(g.variable(t, false), g.f("%s{}", t), g.f("%s{%s: %s}", t, g.pointerKey(t), g.expr("int", d-1)))
	case "func(int) int":
		if g.one(10) {
			return "nil"
		}
		return g.pick("fx", "gst.Sum", "gp.Sum", "zero[func(int) int]()", "twice(fx)", "gsi.Push", "twice[int](fx)", g.f("func(x int) int { return x %s %s }", g.pick("+", "*", "-", "^"), g.expr("int", 0)))
	case "error":
		return g.pick("nil", "errBase", g.f("errors.New(%s)", g.expr("string", d-1)), g.f("ErrK{%s}", g.expr("K", d-1)), g.f("&ErrP{%s, gerr}", g.expr("int", d-1)), `fmt.Errorf("w: %w", errBase)`,
			g.f(`fmt.Errorf("%%d %%w", %s, gerr)`, g.expr("int", d-1)))
	}
	panic("no expression of type " + t)
}

func paren(s string) string { return "(" + s + ")" }

func (g *fuzzer) intExpr(t string, d int) string {
	if d <= 0 || g.one(6) {
		if t == "Level" {
			return g.pick("Low", "Mid", "High")
		}
		if t == "int" && g.one(3) {
			return g.pick("'a'", "'é'", "0x1f", "1_000", "-7", "-1")
		}
		return g.f("%s(%d)", t, g.r.Intn(8))
	}
	sub := func() string { return paren(g.expr(t, d-1)) }
	if t == "int" && !g.one(3) {
		n := func() string { return g.expr("int", d-1) }
		switch g.r.Intn(31) {
		case 24:
			return g.pick(g.f("total(%s, %s)", n(), n()), g.f("int(total[int8](%s, 7))", g.expr("int8", d-1)), g.f("int(total([]uint8{%s, 9}...))", g.expr("uint8", d-1)))
		case 25:
			return g.f("larger(%s, %s)", n(), n())
		case 26:
			return g.f("fold(%s, %s, func(a int, x int) int { return a*2 + x })", g.variable("[]int", false), n())
		case 27:
			return g.f("%s.Get()", g.variable(g.pick("Has[int]", "Two[string, int]"), false))
		case 28:
			return g.f("%s.Len()", g.variable("St[int]", false))
		case 29:
			return g.f("gmt[%s]", g.expr("Two[int8, Level]", d-1))
		case 30:
			return g.f("len(apply(%s, func(s string) K { return K{Y: s} }))", g.expr("[]string", d-1))
		case 0:
			return g.f("len(%s)", g.expr(g.pick("string", "[]int", "map[string]int", "[]S", "[3]int", "[]string", "map[int][]int"), d-1))
		case 1:
			return g.f("cap(%s)", g.expr(g.pick("[]int", "[3]int"), d-1))
		case 2:
			return g.f("%s[%s]", g.variable("[]int", false), g.index(2, d))
		case 3:
			return g.f("%s[%s]", g.variable("[3]int", false), g.index(3, d))
		case 4:
			return g.f("%s[%s]", g.variable("map[string]int", false), g.key(d))
		case 5:
			return g.f("%s.A", g.variable(g.pick("S", "S", "*S"), false))
		case 6:
			return g.f("%s.C[%s]", g.variable("S", false), g.index(2, d))
		case 7:
			return g.f("fx(%s)", n())
		case 8:
			return g.f("%s.Sum(%s)", g.variable(g.pick("S", "S", "*S"), false), n())
		case 9:
			return g.f("sum(%s)", g.pick("", n(), n()+", "+n(), g.expr("[]int", d-1)+"..."))
		case 10:
			return g.f("strings.%s(%s, %s)", g.pick("Index", "LastIndex", "Count", "Compare"), g.expr("string", d-1), g.expr("string", d-1))
		case 11:
			return g.f("slices.Index(%s, %s)", g.expr("[]int", d-1), n())
		case 12:
			return g.pick("gn.V", "gn.X", "gn.Next.V", "gk.X", "gn.Next.K.X")
		case 13:
			return g.f("gmat[%s][%s]", g.index(2, d), g.index(2, d))
		case 14:
			return g.f("gms[%s].C[%d]", g.expr("K", d-1), g.r.Intn(2))
		case 15:
			return g.f("func(a, b int) int { if a > b { return a - b }; return b }(%s, %s)", n(), n())
		case 16:
			return g.f("gml[%s][%s]", g.pick("1", "1", n()), g.index(2, d))
		case 17:
			return g.f("len(%s.E)", g.expr("S", 0))
		case 18:
			t := g.pointerMap()
			return g.f("%s[%s]", g.variable(t, false), g.pointerKey(t))
		case 19:
			return g.f("len(%s)", g.variable(g.pointerMap(), false))
		case 20:
			return g.f("%s.Sum(%s)", g.variable(g.pick("Summer", "Summer", "Box"), false), n())
		case 21:
			return g.f("%s[%s]", g.variable("map[any]int", false), g.pick(g.anyKey(d), g.expr("any", d-1)))
		case 22:
			return g.f("slices.Index(%s, %s)", g.variable("[]any", false), g.expr("any", d-1))
		case 23:
			if g.one(4) {
				return g.f("%s.(int)", paren(g.expr("any", d-1)))
			}
			return "len(kind(ga))"
		}
	}
	switch g.r.Intn(9) {
	case 0:
		return g.pick("-", "^", "+") + sub()
	case 1:
		return g.f("(%s %s %s)", sub(), g.pick("<<", ">>"), g.pick("1", "3", "gu8", "uint(9)", paren(g.expr("uint8", d-1)+"&63")))
	case 2, 3:
		return g.f("%s(%s)", t, g.expr(g.pick(intTypes...), d-1))
	case 4:
		return g.f("%s(%s, %s)", g.pick("min", "max"), sub(), sub())
	case 5:
		if t == "uint8" {
			return g.f("%s[%s]", g.variable("string", false), g.index(2, d))
		}
	case 6:
		return g.f("(%s %s %s)", sub(), g.pick("/", "%"), g.pick(t+"(3)", sub(), paren(sub()+"|1")))
	}
	return g.f("(%s %s %s)", sub(), g.pick("+", "-", "*", "&", "|", "^", "&^"), sub())
}

func (g *fuzzer) stringExpr(d int) string {
	if d <= 0 || g.one(5) {
		return g.pick(`""`, `"a"`, `"b,a"`, `"xé 日"`, "`r\\n`", `" t\t"`, `"A\"q"`)
	}
	s := func() string { return g.expr("string", d-1) }
	switch g.r.Intn(22) {
	case 18:
		return g.f("holds[%s](%s)", g.pick("int", "string", "any", "Level", "Summer", "error", "[]int", "*S"), g.concrete("any", d))
	case 19:
		return g.f("larger(%s, %s)", s(), s())
	case 20:
		return g.f(`strings.Join(apply(%s, func(x int) string { return %s }), ",")`, g.variable("[]int", false), g.pick("strconv.Itoa(x)", "gs", "holds[int](x)"))
	case 21:
		return g.f(`twice(func(s string) string { return s + %s })("t")`, s())
	case 16:
		return g.f("%s.Key()", g.variable("Keyer", false))
	case 17:
		return g.f("kind(%s)", g.concrete("any", d))
	case 0, 1:
		return g.f("(%s + %s)", s(), s())
	case 2:
		return g.f("strconv.Itoa(%s)", g.expr("int", d-1))
	case 3:
		return g.f("%s[%d:]", g.variable("string", false), g.r.Intn(3))
	case 4:
		return g.f("%s[%d:%d]", g.variable("string", false), g.r.Intn(2), 1+g.r.Intn(2))
	case 5:
		return g.f("strings.%s(%s)", g.pick("ToUpper", "ToLower", "TrimSpace"), s())
	case 6:
		return g.f("strings.%s(%s, %s)", g.pick("Trim", "TrimPrefix", "TrimSuffix"), s(), s())
	case 7:
		return g.f("strings.ReplaceAll(%s, %s, %s)", s(), s(), g.pick(`"-"`, `""`))
	case 8:
		return g.f("strings.Join(%s, %s)", g.expr("[]string", d-1), g.pick(`","`, `""`))
	case 9, 10, 11:
		return g.format(d)
	case 12:
		return g.pick(g.expr("K", 0)+".Key()", "gn.Key()", "gl.String()", "gst.D", "gp.D", "gss[1].D")
	case 13:
		return g.f("string(rune(%s))", g.pick("'a'+gi", "233", "gi32"))
	case 14:
		return g.f("strconv.Quote(%s)", s())
	}
	return g.f("strings.Repeat(%s, %d)", s(), g.r.Intn(3))
}

func (g *fuzzer) format(d int) string {
	t := g.anyType()
	for t == "func(int) int" || t == "*S" || t == "*Node" || t == "map[*S]int" || t == "map[Ref]int" || t == "map[error]int" ||
		t == "Keyer" || t == "Summer" || t == "any" || t == "[]any" || t == "map[any]int" || t == "Box" || t == "Has[int]" || t == "*List[int8]" { // these can print as addresses
		t = g.anyType()
	}
	x := g.expr(t, d-1)
	if x == "nil" {
		x = "gerr"
	}
	if g.one(6) {
		return g.f("fmt.Sprint([]any{%s, %s, nil, any(%[1]s)}...)", x, g.expr("int", d-1))
	}
	if g.one(6) {
		return g.f(`fmt.Sprintf("%%v %%v", []any{%s, struct{ X any }{%s}}, any(%s))`, x, g.expr("Level", d-1), x)
	}
	switch {
	case g.one(4):
		return g.f("fmt.Sprint(%s, %s)", x, g.pick("gi", "gs", `"-"`, "gb"))
	case g.one(8):
		return g.f("fmt.Sprintln(%s, gi)", x)
	case t == "Level":
		return g.f(`fmt.Sprintf("%s", %s)`, g.pick("%v", "%d", "%s"), x)
	case isIntType(t):
		return g.f(`fmt.Sprintf("%s", %s)`, g.pick("%d", "%v", "%x", "%X", "%o", "%b", "%q", "%c", "%U", "%5d", "%-4d|", "%03d", "%+d"), x)
	case t == "string":
		return g.f(`fmt.Sprintf("%s", %s)`, g.pick("%s", "%q", "%v", "%x", "%5s|", "%-5s|"), x)
	}
	return g.f(`fmt.Sprintf("%s", %s)`, g.pick("%v", "%v", "<%v>%%", "%v %v"), x)
}

func (g *fuzzer) boolExpr(d int) string {
	if d <= 0 {
		return g.pick("true", "false", "gi > gj", "gb")
	}
	switch g.r.Intn(17) {
	case 15:
		t := g.pick("int", "string", "K", "any", "Two[string, int]", "Has[int]", "*S")
		return g.f("same[%s](%s, %s)", t, g.expr(t, d-1), g.expr(t, d-1))
	case 16:
		return g.f("gtw.Is(%s)", g.expr("string", d-1))
	case 12:
		t := g.pick("any", "any", "Summer", "Keyer", "Box", "Has[int]")
		return g.f("(%s %s %s)", g.variable(t, false), g.pick("==", "!="), paren(g.expr(t, d-1)))
	case 13:
		t := g.pick("int", "Level", "*S", "string", "K", "Summer")
		return g.f("(%s == %s)", g.variable("any", false), paren(g.expr(t, d-1)))
	case 14:
		return g.f("(%s == nil)", g.variable(g.pick("any", "Summer", "Keyer"), false))
	case 0:
		return g.f("(%s && %s)", g.expr("bool", d-1), g.expr("bool", d-1))
	case 1:
		return g.f("(%s || %s)", g.expr("bool", d-1), g.expr("bool", d-1))
	case 2:
		return g.f("!(%s)", g.expr("bool", d-1))
	case 3:
		t := g.pick("[3]int", "K", "[2][2]int", "bool", "*S", "*Node")
		a, b := g.variable(t, false), g.expr(t, d-1)
		return g.f("(%s %s (%s))", a, g.pick("==", "!="), b)
	case 4:
		return g.f("(%s %s nil)", g.variable(g.pick("map[string]int", "error", "*S", "func(int) int"), false), g.pick("==", "!="))
	case 5:
		return g.f("errors.Is(%s, errBase)", g.expr("error", d-1))
	case 6:
		return g.f("strings.%s(%s, %s)", g.pick("Contains", "HasPrefix", "HasSuffix", "EqualFold", "ContainsAny"), g.expr("string", d-1), g.expr("string", d-1))
	case 7:
		return g.f("slices.Contains(%s, %s)", g.expr("[]int", d-1), g.expr("int", d-1))
	}
	t := g.pick(append([]string{"string", "float64"}, intTypes...)...)
	return g.f("(%s %s %s)", g.expr(t, d-1), g.pick("==", "!=", "<", "<=", ">", ">="), g.expr(t, d-1))
}

// place is something of type t that can be assigned.
func (g *fuzzer) place(t string) string {
	switch t {
	case "int":
		switch g.r.Intn(16) {
		case 0:
			return g.f("%s[%s]", g.variable("[]int", false), g.index(2, 2))
		case 1:
			return g.f("%s[%s]", g.variable("[3]int", false), g.index(3, 2))
		case 2:
			return g.f("%s[%s]", g.variable("map[string]int", false), g.key(2))
		case 3:
			return g.f("%s.A", g.variable(g.pick("S", "*S"), false))
		case 4:
			return g.f("%s.C[%s]", g.variable(g.pick("S", "*S"), false), g.index(2, 2))
		case 5:
			return g.pick("gn.V", "gn.X", "gn.Next.V", "gk.X")
		case 6:
			return g.f("gmat[%s][%s]", g.index(2, 1), g.index(2, 1))
		case 7:
			return g.f("gss[%s].A", g.index(2, 1))
		case 8:
			return g.f("gml[1][%s]", g.index(2, 1))
		}
	case "S":
		if g.one(3) {
			return g.pick("*gp", "gss[0]", "gss[fx(1)]", "gms[gk]", "gms[K{1, \"x\"}]")
		}
	case "string":
		if g.one(4) {
			return g.pick("gst.D", "gp.D", "gk.Y", "gstr[0]", "gss[0].D")
		}
	case "[]int":
		if g.one(4) {
			return g.pick("gst.E", "gp.E", "gml[gi&3]", "gml[1]")
		}
	case "*Node":
		if g.one(4) {
			return "gn.Next"
		}
	}
	return g.variable(t, true)
}

func (g *fuzzer) value(t string) string {
	if ifaces[t] != nil && !g.one(4) {
		return g.concrete(t, 1+g.r.Intn(3))
	}
	x := g.expr(t, 1+g.r.Intn(3))
	if t == "string" {
		return "clip(" + x + ")"
	}
	return x
}

func (g *fuzzer) block(b *strings.Builder, n int) {
	mark := len(g.vars)
	g.depth++
	for i := 0; i < n; i++ {
		g.stmt(b)
	}
	g.depth--
	g.vars = g.vars[:mark]
}

func (g *fuzzer) define(b *strings.Builder, name, t string, fixed bool) {
	g.vars = append(g.vars, fvar{name, t, fixed})
	fmt.Fprintf(b, "_ = %s\n", name)
}

func (g *fuzzer) stmt(b *strings.Builder) {
	w := func(format string, a ...any) { fmt.Fprintf(b, format+"\n", a...) }
	if g.depth < 4 && g.one(3) {
		g.compound(b)
		return
	}
	switch g.r.Intn(48) {
	case 45, 46: // what panics here goes no further
		g.recovers = true
		outer := *g
		w("func() {")
		if g.one(3) {
			w("defer func() { show(fmt.Sprint(recover() == nil)) }()")
		}
		w("defer func() { r := recover(); _, ok := r.(error); show(fmt.Sprint(\"rec \", ok, r)) }()")
		g.action, g.loops, g.calm, g.result, g.named, g.muts = false, nil, 0, "", false, nil
		g.block(b, 1+g.r.Intn(3))
		if g.one(2) {
			w("%s", g.pick("gq.A++", "gmn[\"a\"]++", "gsl[len(gsl)]++", "gsl = gsl[2:gi&1]", "gi /= gi&0", "gi = ga.(Has[int]).Get()", "gsu = ga.(Summer)",
				"gma[any(gsl)]++", "if gerr != nil { panic(gerr) }", "panic(gs)", "panic(errBase)", "panic(ErrK{gk})", "gsl = make([]int, gj)", "gi = gfn(1)", "gst = *gq", "gs = gs[gi:]", "_ = gsl[gi:gj:4]"))
		}
		w("}()")
		n := g.n
		outer.recovers = g.recovers
		*g = outer
		g.n = n
	case 47:
		w("show(fmt.Sprint(recover()))")
	case 41:
		x := g.variable("[]S", true)
		w("if len(%s) < 6 { %s = append(%s, %s) }", x, g.variable("[]S", true), x, g.pick(g.expr("S", 1), "gst", "gss[0]", "gss[:1]..."))
	case 42:
		v := g.fresh()
		w("%s := append(gss%s, %s)", v, g.pick("", "[:1]", "[:0]", "[1:]"), g.expr("S", 1))
		w("%s[0].A ^= %s; %[1]s[0].C[1]++", v, g.expr("int", 1))
		g.define(b, v, "[]S", false)
	case 43:
		w("%s", g.pick("slices.Reverse(gss)", "copy(gss, gss[1:])", "copy(gss[1:], gss)", "clear(gss[1:])", "gp = &gss[0]", "gp = &gss[1]", "gq = &gss[0]",
			"sort.Slice(gss, func(i, j int) bool { return gss[i].A < gss[j].A })", "gst = gss[0]"))
	case 44:
		v := g.fresh()
		w("%s := [][2]int{{1, 2}, {%s, 4}}; %s = append(%s, garr2(%s)); gi ^= %s[1][0] + %s[2][1]", v, g.expr("int", 1), v, v, g.expr("int", 1), v, v)
	case 35:
		w("%s.Push(%s)", g.variable("St[int]", false), g.expr("int", 2))
	case 36:
		v, ok := g.fresh(), g.fresh()
		w("%s, %s := %s.Pop()", v, ok, g.variable("St[int]", false))
		g.define(b, v, "int", false)
		g.define(b, ok, "bool", false)
	case 37:
		v, ok := g.fresh(), g.fresh()
		t := g.pick("int", "string", "*S", "Level", "Summer", "Two[string, int]", "Has[int]")
		w("%s, %s := as[%s](%s)", v, ok, t, g.variable("any", false))
		g.define(b, v, t, false)
		g.define(b, ok, "bool", false)
	case 38:
		w("%s.Each(func(i, x int) { %s ^= x << (i & 7) })", g.variable("St[int]", false), g.variable("int", true))
	case 39:
		w("gsp.Push(%s)", g.expr("Two[string, int]", 2))
		w("if len(gmt) < 5 { gmt[%s]++ }", g.expr("Two[int8, Level]", 1))
	case 40:
		if !g.params {
			break
		}
		v := g.fresh()
		w("%s", g.pick(
			g.f("var %s T; ga = %s", v, v),
			g.f("if %s, ok := ga.(T); ok { show(kind(%s)) }", v, v),
			g.f("%s := map[U][]T{}; var u U; %s[u] = append(%s[u], zero[T]()); show(fmt.Sprint(len(%s[u])))", v, v, v, v),
			g.f("type %s struct { X U; Y []T }; ga = %s{Y: make([]T, 1)}", v, v),
			g.f("%s := func(u U) any { return Two[U, T]{A: u} }; ga = %s(zero[U]())", v, v),
			g.f("switch %s := ga.(type) { case []T: show(strconv.Itoa(len(%s))); case Has[T]: show(\"has\") }", v, v),
			g.f("var %s, _ = as[U](ga); show(fmt.Sprint(same(%s, zero[U]())))", v, v),
			g.f("for _, %s := range []any{zero[T](), zero[U]()} { show(holds[T](%s)) }", v, v),
			"show(holds[U](ga))"))
	case 27, 28:
		t := g.pointerMap()
		m := g.variable(t, false)
		w("if len(%s) < 5 { %s[%s] %s %s }", m, m, g.pointerKey(t), g.pick("=", "+="), g.expr("int", 2))
	case 29:
		t := g.pointerMap()
		m, k, v := g.variable(t, false), g.fresh(), g.fresh()
		if g.one(2) {
			w("delete(%s, %s)", m, g.pointerKey(t))
		} else {
			w("for %s, %s := range %s { gi ^= %s; %s[%s]++ }", k, v, m, v, m, k)
		}
	case 30:
		m := g.variable("map[any]int", false)
		w("if len(%s) < 8 { %s[%s] %s %s }", m, m, g.anyKey(2), g.pick("=", "+="), g.expr("int", 2))
	case 31:
		m := g.variable("map[any]int", false)
		if g.one(2) {
			w("delete(%s, %s)", m, g.anyKey(2))
		} else {
			w("for _, v := range %s { gi ^= v }", m)
		}
	case 32:
		v, ok := g.fresh(), g.fresh()
		t := g.pick("int", "string", "*S", "S", "Level", "Summer", "Keyer", "error", "[]int")
		w("%s, %s := %s.(%s)", v, ok, g.variable("any", false), t)
		g.define(b, v, t, false)
		g.define(b, ok, "bool", false)
	case 33:
		v := g.fresh()
		w("var %s %s", v, g.pick("*ErrP", "ErrK", "Keyer"))
		w("if errors.As(%s, &%s) { show(fmt.Sprint(%[2]s != nil)) }", g.expr("error", 2), v)
	case 34:
		x := g.variable("[]any", false)
		w("if len(%s) < 9 { gas = append(%s, %s, %s) }", x, x, g.concrete("any", 2), g.pick("ga", "gsu", "nil"))
	case 0, 1, 2: // a new variable
		t, name := g.anyType(), g.fresh()
		switch g.r.Intn(3) {
		case 0:
			w("var %s %s", name, t)
		case 1:
			w("var %s %s = %s", name, t, g.value(t))
		default:
			if x := g.value(t); x == "nil" {
				w("var %s %s = nil", name, t)
			} else {
				w("%s := %s", name, x)
				if t == "error" || t == "map[string]int" || ifaces[t] != nil { // the type may be another
					w("_ = %s", name)
					return
				}
			}
		}
		g.define(b, name, t, false)
	case 3, 4, 5, 6:
		t := g.anyType()
		if p := g.place(t); p != "" {
			w("%s = %s", p, g.value(t))
		}
	case 7, 8:
		t := g.pick(intTypes...)
		w("%s %s %s", g.place(t), g.pick("+=", "-=", "*=", "|=", "&=", "^=", "&^="), g.expr(t, 2))
	case 9:
		w("%s %s %s", g.place("int"), g.pick("/=", "%=", "<<=", ">>="), g.pick("3", "2", "(gi|1)&7"))
	case 10:
		w("%s%s", g.place(g.pick("int", "int", "uint8", "int8", "float64")), g.pick("++", "--"))
	case 11: // several at once; their places must be apart
		t, u := g.anyType(), g.anyType()
		p, q := g.place(t), g.place(u)
		if p != q {
			w("%s, %s = %s, %s", p, q, g.value(t), g.value(u))
		}
	case 12:
		w("%s, %s = pair(%s, %s)", g.variable("int", true), g.pick("gj", "_"), g.expr("int", 2), g.expr("int", 2))
	case 13:
		x := g.variable("[]int", true)
		w("if len(%s) < 9 { %s = append(%s, %s) }", x, g.variable("[]int", true), x,
			g.pick(g.expr("int", 2), g.expr("int", 2)+", "+g.expr("int", 1), "gsl[:min(2, len(gsl))]..."))
	case 14:
		w("%s", g.pick(
			g.f("delete(%s, %s)", g.variable("map[string]int", false), g.key(1)),
			g.f("clear(%s)", g.variable(g.pick("map[string]int", "[]int"), false)),
			g.f("copy(%s, %s)", g.variable("[]int", false), g.expr("[]int", 2)),
			"copy(gsl[1:], gsl)",
			g.f("%s = copy(gsm, gsl)", g.variable("int", true)),
			g.f("slices.Sort(%s)", g.variable("[]int", false)),
			g.f("slices.Reverse(%s)", g.variable("[]int", false)),
			g.f("sort.Slice(%s, func(i, j int) bool { return i > j })", "[]int{1}"),
			"slices.SortFunc(gss, func(a, b S) int { return a.A - b.A })",
			"sort.Strings(gstr)"))
	case 15:
		a, ok := g.fresh(), g.fresh()
		w("%s, %s := %s[%s]", a, ok, g.variable("map[string]int", false), g.key(2))
		g.define(b, a, "int", false)
		g.define(b, ok, "bool", false)
	case 16:
		w("%s.Add(%s)", g.variable(g.pick("S", "*S"), false), g.expr("int", 2))
	case 17:
		w("%s.Bump(%s)", g.pick("gk", "gn", "gn.Next", g.variable("K", false)), g.expr("int", 1))
	case 18: // a call that may change variables, on its own
		if len(g.muts) > 0 {
			w("%s = %s(%s)", g.variable("int", true), g.pick(g.muts...), g.expr("int", 2))
		}
	case 19:
		w("if %s != nil { %s = %[1]s(%s) }", g.variable("func(int) int", false), g.variable("int", true), g.expr("int", 1))
	case 20, 21: // a closure that changes what it captured
		name := g.fresh()
		outer := *g
		w("%s := func(x int) int {", name)
		g.vars = append(g.vars, fvar{name: "x", typ: "int"})
		g.action, g.loops, g.calm, g.result = false, nil, 0, "int"
		g.named = false
		g.muts = nil
		g.block(b, 1+g.r.Intn(2))
		w("return x + %s", g.expr("int", 1))
		w("}")
		n := g.n
		outer.recovers = g.recovers
		*g = outer
		g.n = n
		g.define(b, name, "func(int) int", false)
		w("%s = %s(%s)", g.variable("int", true), name, g.expr("int", 1))
	case 22:
		if g.calm == 0 && g.one(3) {
			g.recovers = true
			then := g.pick("", "", g.f("%s = x", g.variable("int", true)), `if x&1 == 0 { panic("again") }`, "panic(r)")
			if g.named {
				then = "res ^= x"
			}
			w("defer func(x int) { if r := recover(); r != nil { show(fmt.Sprint(\"got \", r)); %s } }(%s)", then, g.expr("int", 1))
		} else if g.calm == 0 {
			w("defer func(x int) { %s = x %s %s; show(\"defer\") }(%s)", g.variable("int", true), g.pick("+", "^"), g.variable("int", false), g.expr("int", 1))
		}
	case 23:
		switch {
		case g.action && g.calm == 0:
			w("tla.Yield()")
		case g.named:
			w("res %s %s", g.pick("=", "+=", "^="), g.expr("int", 2))
		}
	case 24:
		w("show(%s)", g.format(3))
	case 25:
		if g.calm == 0 && g.one(4) {
			w("if %s { panic(%s) }", g.expr("bool", 1), g.expr("string", 1))
		} else if g.calm == 0 {
			g.ret(b, true)
		}
	case 26:
		if len(g.loops) > 0 && g.calm == 0 {
			w("if %s { %s %s }", g.expr("bool", 2), g.pick("break", "continue"), g.pick("", g.pick(g.loops...)))
		}
	}
}

func (g *fuzzer) ret(b *strings.Builder, cond bool) {
	x := "return"
	if g.result != "" && !(g.named && g.one(3)) {
		x += " " + g.expr(g.result, 2)
		if len(g.muts) > 0 && g.one(3) {
			x = g.f("return %s(%s)", g.pick(g.muts...), g.expr("int", 1))
		}
	}
	if cond {
		x = g.f("if %s { %s }", g.expr("bool", 2), x)
	}
	b.WriteString(x + "\n")
}

func (g *fuzzer) compound(b *strings.Builder) {
	w := func(format string, a ...any) { fmt.Fprintf(b, format+"\n", a...) }
	n := func() int { return 1 + g.r.Intn(3) }
	mark := len(g.vars)
	defer func() { g.vars = g.vars[:mark] }()
	loop := func(head string, a ...any) string {
		label := g.fresh() + "L"
		w("%s:", label)
		w(head+" {", a...)
		w("if false { continue %s }", label)
		g.loops = append(g.loops, label)
		return label
	}
	unloop := func() { g.loops = g.loops[:len(g.loops)-1] }
	switch g.r.Intn(13) {
	case 0, 1:
		w("if %s {", g.expr("bool", 3))
		g.block(b, n())
		if g.one(2) {
			w("} else {")
			g.block(b, n())
		}
		w("}")
	case 2:
		v := g.fresh()
		w("if %s := %s; %s > %s {", v, g.f("int(%s)", g.expr("int", 2)), v, g.expr("int", 1))
		g.vars = append(g.vars, fvar{name: v, typ: "int"})
		g.block(b, n())
		w("} else if %s != 0 {", v)
		g.block(b, n())
		w("}")
	case 3:
		v := g.fresh()
		loop("for %s := 0; %s < %d; %s++", v, v, 1+g.r.Intn(3), v)
		g.vars = append(g.vars, fvar{v, "int", true})
		g.block(b, n())
		unloop()
		w("}")
	case 4:
		v := g.fresh()
		loop("for %s := range %d", v, 1+g.r.Intn(3))
		g.define(b, v, "int", false)
		g.block(b, n())
		unloop()
		w("}")
	case 5, 6:
		k, v := g.fresh(), g.fresh()
		t := g.pick("[]int", "[]int", "[3]int", "string", "[]S", "[]string")
		x := g.expr(t, 1)
		if x == "nil" {
			x = "gsl"
		}
		loop("for %s, %s := range %s", k, v, paren(x))
		g.define(b, k, "int", false)
		g.define(b, v, map[string]string{"[]int": "int", "[3]int": "int", "string": "int32", "[]S": "S", "[]string": "string"}[t], false)
		g.block(b, n())
		unloop()
		w("}")
	case 7: // the order of a map is not Go's to give
		k, v := g.fresh(), g.fresh()
		w("for %s, %s := range %s {", k, v, g.variable("map[string]int", false))
		w("%s ^= %s*len(%s) + int(%s[0])", g.pick("gi", "gj"), v, k+`+"a"`, paren(k+`+"b"`))
		w("}")
	case 8:
		t := g.pick("int", "string", "Level", "int8", "bool")
		w("switch %s {", g.expr(t, 2))
		for i := 0; i < 1+g.r.Intn(3); i++ {
			w("case %s:", g.pick(g.expr(t, 1), g.expr(t, 1)+", "+g.expr(t, 1)))
			g.block(b, n())
			if g.one(3) {
				w("fallthrough")
			} else if g.one(5) {
				w("if %s { break }", g.expr("bool", 1))
				g.block(b, 1)
			}
		}
		w("default:")
		g.block(b, 1)
		w("}")
	case 9:
		w("switch {")
		w("default:")
		g.block(b, 1)
		for i := 0; i < 1+g.r.Intn(2); i++ {
			w("case %s:", g.expr("bool", 2))
			g.block(b, n())
		}
		w("}")
	case 11, 12:
		v := g.fresh()
		w("switch %s := %s.(type) {", v, paren(g.expr("any", 2)))
		seen := map[string]bool{}
		for i := 0; i < 2+g.r.Intn(3); i++ {
			t := g.pick("int", "string", "*S", "S", "Level", "K", "Summer", "Keyer", "error", "[]int", "*Node", "nil", "int8, bool")
			if seen[t] {
				continue
			}
			seen[t] = true
			w("case %s:", t)
			mark := len(g.vars)
			if t == "nil" || t == "int8, bool" {
				g.define(b, v, "any", false)
			} else {
				g.define(b, v, t, false)
			}
			g.block(b, n())
			if g.one(5) {
				w("if %s { break }", g.expr("bool", 1))
			}
			g.vars = g.vars[:mark]
		}
		w("default:")
		w("_ = %s", v)
		w("}")
	case 10:
		w("{")
		t := g.pick("int", "string", "[]int")
		if v := g.variable(t, true); v != "" && !strings.HasPrefix(v, "g") { // shadow it
			w("%s := %s", v, v)
			w("_ = %s", v)
		}
		g.block(b, n())
		w("}")
	}
}

// fuzzCase is two actions, called one after the other, and their helpers.
// CASE stands for its number.
func fuzzCase(r *rand.Rand) string {
	g := &fuzzer{r: r}
	var b strings.Builder
	var muts []string
	body := func(n int) {
		g.vars = append(append([]fvar(nil), fuzzGlobals...), g.vars...)
		g.block(&b, n)
	}
	for i := 0; i < r.Intn(3); i++ {
		name := fmt.Sprintf("hCASE%c", 'a'+i)
		g.vars, g.result, g.named, g.action = []fvar{{name: "x", typ: "int"}}, "int", g.one(2), false
		g.muts = muts
		params, call := "", name
		g.params = g.one(2)
		if g.params {
			params = "[T any, U comparable]"
			call = name + g.pick("[int, string]", "[S, int8]", "[[]int, *S]", "[any, K]", "[Two[string, int], Level]", "[error, any]")
		}
		if g.named {
			fmt.Fprintf(&b, "func %s%s(x int) (res int) {\n", name, params)
		} else {
			fmt.Fprintf(&b, "func %s%s(x int) int {\n", name, params)
		}
		body(1 + r.Intn(4))
		g.ret(&b, false)
		b.WriteString("}\n")
		muts = append(muts, call)
	}
	for _, name := range []string{"CCASEa", "CCASEb"} {
		g.vars, g.result, g.named, g.action, g.muts = nil, "", false, true, muts
		g.params = false
		fmt.Fprintf(&b, "func %s() {\n", name)
		body(2 + r.Intn(5))
		b.WriteString("}\n")
	}
	if g.recovers {
		return fxCall.ReplaceAllString(b.String(), "quiet")
	}
	return b.String()
}

var fxCall = regexp.MustCompile(`\bfx\b`)
