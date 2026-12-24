package replay

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"math/rand"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/hunghg255/tla-go/internal/interp"
	"github.com/hunghg255/tla-go/internal/model"
)

// TestFuzzAgainstGo runs random Go in the interpreter and as a compiled
// program, and compares every variable after every step. The replay of a
// trace does the same for models with a violation; this covers what models
// that pass rely on.
//
//	TLA_GO_FUZZ=50 TLA_GO_FUZZ_SEED=7 go test -run Fuzz ./internal/replay
//
// runs 50 batches from another seed. A difference is shrunk and printed.
func TestFuzzAgainstGo(t *testing.T) {
	env := func(name string, def int) int {
		if n, err := strconv.Atoi(os.Getenv(name)); err == nil {
			return n
		}
		return def
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("the go command was not found")
	}
	batches, seed := env("TLA_GO_FUZZ", 1), env("TLA_GO_FUZZ_SEED", 1)
	unsupported := map[string]int{}
	ran, panicked, steps := 0, 0, 0
	found := map[string]bool{}
	for i := 0; i < batches; i++ {
		r := rand.New(rand.NewSource(int64(seed + i)))
		var cases []string
		for len(cases) < 250 {
			cases = append(cases, fuzzCase(r))
		}
		cases = wellTyped(t, cases)
		for k, res := range runFuzz(t, cases) {
			ran++
			steps += res.steps
			if res.panicked {
				panicked++
			}
			if res.unsupported != "" {
				unsupported[res.unsupported]++
			}
			if res.diff == "" || len(found) >= 6 {
				continue
			}
			if os.Getenv("TLA_GO_FUZZ_DEBUG") != "" {
				t.Logf("seed %d: %s", seed+i, res.diff)
			}
			src, diff := shrink(t, cases[k], res.diff)
			if key := digits.ReplaceAllString(src, "0"); !found[key] {
				found[key] = true
				t.Errorf("seed %d: %s\n%s", seed+i, diff, src)
			}
		}
	}
	t.Logf("%d programs, %d steps, %d ended in a panic", ran, steps, panicked)
	for msg, n := range unsupported {
		t.Errorf("%d programs stopped with: %s", n, msg)
	}
}

var digits = regexp.MustCompile(`[0-9]+`)

type fuzzResult struct {
	diff        string // where the two part, "" if nowhere
	unsupported string
	panicked    bool
	steps       int
}

func fuzzSource(cases []string) string {
	var b strings.Builder
	b.WriteString(fuzzPrelude + fuzzKeep)
	for i, c := range cases {
		b.WriteString(strings.ReplaceAll(c, "CASE", strconv.Itoa(i)))
	}
	return b.String()
}

var fuzzImporter = importer.ForCompiler(token.NewFileSet(), "source", nil)

type tlaImporter struct{ tla *types.Package }

func (im tlaImporter) Import(path string) (*types.Package, error) {
	if strings.HasSuffix(path, "/tla") {
		return im.tla, nil
	}
	return fuzzImporter.Import(path)
}

// wellTyped drops the cases the compiler would not take: a constant that
// overflows, a duplicate case.
func wellTyped(t *testing.T, cases []string) []string {
	t.Helper()
	stub := types.NewPackage("github.com/hunghg255/tla-go/tla", "tla")
	stub.Scope().Insert(types.NewFunc(0, stub, "Yield", types.NewSignatureType(nil, nil, nil, nil, nil, false)))
	stub.MarkComplete()
	for {
		src := fuzzSource(cases)
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "m.go", src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("the generated program does not parse: %v\n%s", err, src)
		}
		var starts []int // each case's first line
		line := strings.Count(fuzzPrelude+fuzzKeep, "\n") + 1
		for _, c := range cases {
			starts = append(starts, line)
			line += strings.Count(c, "\n")
		}
		bad := map[int]bool{}
		conf := types.Config{Importer: tlaImporter{stub}, Error: func(err error) {
			te := err.(types.Error)
			k := sort.SearchInts(starts, fset.Position(te.Pos).Line+1) - 1
			if k < 0 {
				t.Fatalf("the prelude does not compile: %v", err)
			}
			bad[k] = true
			if os.Getenv("TLA_GO_FUZZ_DEBUG") != "" {
				t.Logf("dropped: %v", te.Msg)
			}
		}}
		conf.Check("m", fset, []*ast.File{f}, nil)
		if len(bad) == 0 {
			return cases
		}
		var kept []string
		for i, c := range cases {
			if !bad[i] {
				kept = append(kept, c)
			}
		}
		cases = kept
	}
}

func runFuzz(t *testing.T, cases []string) []fuzzResult {
	t.Helper()
	if len(cases) == 0 {
		return nil
	}
	src := fuzzSource(cases)
	m, err := model.LoadSource("m.go", src)
	if err != nil {
		t.Fatalf("loading: %v", err)
	}
	compiled := runCompiled(t, m, len(cases))
	in := interp.New(m, interp.Options{StepLimit: 200_000})
	inits, err := in.InitStates()
	if err != nil {
		t.Fatalf("the prelude's variables: %v", err)
	}
	actions := map[string]int{}
	for i, a := range m.Actions {
		actions[a.Name] = i
	}
	out := make([]fuzzResult, len(cases))
	for i := range cases {
		out[i] = fuzzCompare(m, in, inits[0], [2]int{actions[fmt.Sprintf("C%da", i)], actions[fmt.Sprintf("C%db", i)]}, compiled[i])
	}
	return out
}

// fuzzCompare runs a case in the interpreter next to what the compiled
// program printed.
func fuzzCompare(m *model.Model, in *interp.Interp, s *interp.State, actions [2]int, lines []string) (res fuzzResult) {
	defer func() {
		if r := recover(); r != nil {
			res.diff = fmt.Sprintf("the interpreter crashed: %v", r)
		}
	}()
	next := func() string {
		if len(lines) == 0 {
			return "nothing"
		}
		l := lines[0]
		lines = lines[1:]
		return l
	}
	for _, a := range actions {
		step, err := in.StartWith(s, a, nil, nil)
		for {
			res.steps++
			event := next()
			if err != nil {
				if u, ok := err.(*interp.Unsupported); ok {
					res.unsupported = u.Msg
					return res
				}
				res.panicked = true
				msg := err.Error()
				_, msg, _ = strings.Cut(msg, ": ")
				msg = strings.ReplaceAll(msg, "\n", " ")
				// which of two failures in one expression comes first is Go's choice
				runtimeError := false
				for _, s := range []string{"runtime error", "nil map", "interface conversion", "value method"} {
					runtimeError = runtimeError || strings.Contains(event, s)
				}
				if event == "E panic: again" { // raised by a deferred call: a crash that it hides still counts
					runtimeError = !strings.HasPrefix(msg, "panic")
				}
				if !strings.HasPrefix(event, "E panic") || runtimeError == strings.HasPrefix(msg, "panic") {
					res.diff = fmt.Sprintf("%s: the interpreter fails with %q, Go gives %q", m.Actions[a].Name, msg, event)
				}
				return res
			}
			s = step.Next
			want := "E done"
			if len(s.Tasks) > 0 {
				want = "E yield"
			}
			if event != want {
				res.diff = fmt.Sprintf("%s: the interpreter gives %q, Go gives %q", m.Actions[a].Name, want, event)
				return res
			}
			for i, v := range m.Vars {
				got, _ := strings.CutPrefix(next(), "V "+v.Name+" = ")
				if want := interp.Format(s.Globals[i]); got != want {
					res.diff = fmt.Sprintf("%s: %s is %s in the interpreter, %s in Go", m.Actions[a].Name, v.Name, want, got)
					return res
				}
			}
			if c := interp.Clone(s); !bytes.Equal(in.Encode(c), in.Encode(s)) {
				res.diff = "a state's clone is encoded differently"
				return res
			}
			if len(s.Tasks) == 0 {
				break
			}
			step, err = in.ResumeWith(s, 0, nil)
		}
	}
	return res
}

func runCompiled(t *testing.T, m *model.Model, n int) [][]string {
	t.Helper()
	var b strings.Builder
	b.WriteString(header + "func tlaReplay() {\n\ttlaruntime.SetScheduler(tlaYield)\n\ttlaclock.SetSleep(tlaYield)\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "\ttlaCase(C%da, C%db)\n", i, i)
	}
	b.WriteString("}\n\nfunc tlaCase(fs ...func()) {\n\ttlaEmit(\"C\")\n")
	for _, init := range m.Info.InitOrder { // the variables start afresh
		var rhs bytes.Buffer
		if err := format.Node(&rhs, m.Fset, init.Rhs); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "\t%s = %s\n", init.Lhs[0].Name(), rhs.String())
	}
	for _, v := range m.Vars {
		if v.Init == nil {
			fmt.Fprintf(&b, "\ttlaZero(&%s)\n", v.Name)
		}
	}
	b.WriteString(`	for _, f := range fs {
		tlaStart(1, f)
		for tlaDump(); tlaTasks[1] != nil; tlaDump() {
			tlaResume(1)
		}
		if tlaFailed {
			tlaFailed = false
			return
		}
	}
}

func tlaZero[T any](p *T) { var z T; *p = z }

func tlaDump() {
`)
	for _, v := range m.Vars {
		fmt.Fprintf(&b, "\ttlaEmit(\"V %s = \" + tlaFormat(&%s))\n", v.Name, v.Name)
	}
	b.WriteString("}\n\nvar tlaFailed bool\n")
	b.WriteString(strings.Replace(runtimeSource, `ev := <-tlaEvents`, "ev := <-tlaEvents\n\ttlaFailed = ev != \"yield\" && ev != \"done\"", 1))
	dir := t.TempDir()
	if err := writeModule(dir, m, b.String()); err != nil {
		t.Fatal(err)
	}
	// Without optimizations: from Go 1.21 to 1.24 the optimizer may drop the
	// panic of a nil pointer whose field is read but not used, a bug fixed
	// in 1.25 that the fuzzer found again.
	cmd := exec.Command("go", "run", "-gcflags=tlagoreplay/...=-N -l", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off", "GOTOOLCHAIN=local", "GOPROXY=off")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("the compiled program: %v\n%.3000s", err, stderr.String())
	}
	var out [][]string
	for _, line := range strings.Split(stdout.String(), "\n") {
		line, ok := strings.CutPrefix(line, marker)
		switch {
		case !ok:
		case line == "C":
			out = append(out, nil)
		default:
			out[len(out)-1] = append(out[len(out)-1], line)
		}
	}
	if len(out) != n {
		t.Fatalf("the compiled program ran %d of %d cases", len(out), n)
	}
	return out
}

// shrink removes what a differing case does not need. All the smaller
// variants of a round are compiled together.
func shrink(t *testing.T, src, diff string) (string, string) {
	for {
		vs := wellTyped(t, variants(src))
		if len(vs) > 400 {
			vs = vs[:400]
		}
		best := -1
		results := runFuzz(t, vs)
		for i, r := range results {
			if r.diff != "" && len(vs[i]) < len(src) && (best < 0 || len(vs[i]) < len(vs[best])) {
				best = i
			}
		}
		if best < 0 {
			return src, diff
		}
		src, diff = vs[best], results[best].diff
	}
}

// variants returns src with one statement or one operand taken away.
func variants(src string) []string {
	const head = "package m\n"
	var out []string
	for n := 0; ; n++ {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "c.go", head+src, parser.SkipObjectResolution)
		if err != nil {
			return out
		}
		count := 0
		done := false
		edit := func(do func()) { // the n-th edit is done
			if count == n {
				do()
				done = true
			}
			count++
		}
		list := func(l *[]ast.Stmt) {
			for i := range *l {
				s := (*l)[i]
				edit(func() { *l = append((*l)[:i:i], (*l)[i+1:]...) })
				if done {
					return
				}
				if lb, ok := s.(*ast.LabeledStmt); ok {
					edit(func() { (*l)[i] = lb.Stmt })
					s = lb.Stmt
				}
				var body *ast.BlockStmt
				switch s := s.(type) {
				case *ast.IfStmt:
					body = s.Body
					if s.Else != nil {
						edit(func() { s.Else = nil })
					}
				case *ast.ForStmt:
					body = s.Body
				case *ast.RangeStmt:
					body = s.Body
				case *ast.BlockStmt:
					body = s
				}
				if body != nil && !done {
					edit(func() { *l = append(append((*l)[:i:i], body.List...), (*l)[i+1:]...) })
				}
				if done {
					return
				}
			}
		}
		expr := func(e *ast.Expr) {
			switch x := (*e).(type) {
			case *ast.BinaryExpr:
				edit(func() { *e = x.X })
				edit(func() { *e = x.Y })
			case *ast.ParenExpr:
				edit(func() { *e = x.X })
			case *ast.CallExpr:
				for _, a := range x.Args {
					edit(func() { *e = a })
				}
			case *ast.UnaryExpr:
				edit(func() { *e = x.X })
			}
		}
		ast.Inspect(f, func(node ast.Node) bool {
			if done {
				return false
			}
			switch x := node.(type) {
			case *ast.BlockStmt:
				list(&x.List)
			case *ast.CaseClause:
				list(&x.Body)
				for i := range x.List {
					expr(&x.List[i])
				}
			case *ast.SwitchStmt:
				if x.Tag != nil {
					expr(&x.Tag)
				}
			case *ast.BinaryExpr:
				expr(&x.X)
				expr(&x.Y)
			case *ast.ParenExpr:
				expr(&x.X)
			case *ast.UnaryExpr:
				expr(&x.X)
			case *ast.CallExpr:
				for i := range x.Args {
					expr(&x.Args[i])
				}
			case *ast.CompositeLit:
				for i := range x.Elts {
					expr(&x.Elts[i])
				}
			case *ast.KeyValueExpr:
				expr(&x.Value)
			case *ast.IndexExpr:
				expr(&x.Index)
			case *ast.AssignStmt:
				for i := range x.Rhs {
					expr(&x.Rhs[i])
				}
			case *ast.ReturnStmt:
				for i := range x.Results {
					expr(&x.Results[i])
				}
			case *ast.IfStmt:
				expr(&x.Cond)
			case *ast.RangeStmt:
				expr(&x.X)
			case *ast.ValueSpec:
				for i := range x.Values {
					expr(&x.Values[i])
				}
			}
			return !done
		})
		if !done {
			return out
		}
		var b bytes.Buffer
		if format.Node(&b, token.NewFileSet(), f) == nil {
			if again, err := format.Source(b.Bytes()); err == nil {
				out = append(out, strings.TrimPrefix(string(again), "package m\n")+"\n")
			}
		}
	}
}
