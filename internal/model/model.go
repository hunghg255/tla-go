// Package model reads a Go model: it parses and type-checks the files and
// sorts their declarations into state, actions, rules and properties.
package model

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// TlaPath is the import path of the helper package models use.
const TlaPath = "github.com/hunghg255/tla-go/tla"

// PropertyKind says which temporal formula a property function stands for.
type PropertyKind string

const (
	Eventually       PropertyKind = "eventually"        // <>P
	AlwaysEventually PropertyKind = "always_eventually" // []<>P
	EventuallyAlways PropertyKind = "eventually_always" // <>[]P
	LeadsTo          PropertyKind = "leads_to"          // P ~> Q
)

// Fairness of an action.
type Fairness int

const (
	Unfair Fairness = iota
	WeakFair
	StrongFair
)

// Var is one package-level variable: part of the state.
type Var struct {
	Name  string
	Obj   *types.Var
	Init  ast.Expr // nil when the variable has no initializer
	IsAny bool     // //tla:any: start once from every value of its type
	Index int
}

// Param is one parameter of an action.
type Param struct {
	Name   string
	Type   types.Type
	Values []string // Go expressions from //tla:values; nil means the type's domain
}

// Action is an exported function without results.
type Action struct {
	Name     string
	Decl     *ast.FuncDecl
	Params   []Param
	Fairness Fairness
	MaxCalls int      // //tla:max_calls: how many times it may start; 0 means no limit
	Expected []string // //tla:expected: error variables its panics may carry (with --strict-panics)
}

// Rule is a function that takes nothing and returns a bool.
type Rule struct {
	Name string
	Decl *ast.FuncDecl
}

// Property is a rule about the future.
type Property struct {
	Kind  PropertyKind
	Name  string
	Decl  *ast.FuncDecl
	Other *ast.FuncDecl // the right-hand side of leads_to
}

// Skipped records an exported function that is not checked, and why.
type Skipped struct {
	Name   string
	Reason string
}

// Model is a loaded, type-checked model.
type Model struct {
	Name        string // display name, e.g. counter.go
	Fset        *token.FileSet
	Files       []*ast.File
	Pkg         *types.Package
	Info        *types.Info
	Vars        []*Var
	VarIndex    map[*types.Var]int
	Funcs       map[*types.Func]*ast.FuncDecl
	Actions     []*Action
	Invariants  []*Rule
	StepRules   []*Rule // //tla:always
	Constraints []*Rule
	Properties  []*Property
	Skipped     []Skipped
	Inits       []*ast.FuncDecl // func init(), run after the variables' initializers
	NodeIDs     map[ast.Node]int
	TimeUse     ast.Node                   // the first use of time.Now, Since, Until, Sleep or a timer; the model then has a clock
	GoFairness  map[*ast.FuncDecl]Fairness // //tla:fair on a function that goroutines run
	ChanUse     ast.Node                   // the first channel, go statement, select or WaitGroup; the replay cannot follow them
	Nodes       []ast.Node
	Consts      map[*types.Named][]*types.Const
	Selections  map[*ast.SelectorExpr]Selection

	context     *types.Context // makes identical types one
	wrapped     map[ast.Expr]bool
	instances   map[string]*ast.FuncDecl   // the copies of generic functions
	localTypes  map[*types.TypeName]string // the copy each of their local types is in
	sourceNodes int                        // how many Nodes are the model's own; the rest are copies'
}

// Error is a problem with the model itself (it does not parse, does not
// type-check, or uses a directive wrongly).
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func errorf(format string, args ...any) error { return &Error{fmt.Sprintf(format, args...)} }

// Load reads a model from Go files, or from every non-test Go file of a
// directory.
func Load(paths ...string) (*Model, error) {
	var files []string
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, errorf("%v", err)
		}
		if !info.IsDir() {
			files = append(files, p)
			continue
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			return nil, errorf("%v", err)
		}
		for _, e := range entries {
			n := e.Name()
			if strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
				files = append(files, filepath.Join(p, n))
			}
		}
	}
	if len(files) == 0 {
		return nil, errorf("no Go files to check")
	}
	fset := token.NewFileSet()
	m := &Model{Fset: fset, Name: filepath.Base(files[0])}
	if len(files) > 1 {
		m.Name = filepath.Base(filepath.Dir(files[0]))
	}
	for _, f := range files {
		file, err := parser.ParseFile(fset, f, nil, parser.ParseComments)
		if err != nil {
			return nil, errorf("%v", err)
		}
		m.Files = append(m.Files, file)
	}
	return m, m.typeCheck()
}

// LoadSource reads a model from source text; used by tests.
func LoadSource(name, src string) (*Model, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, src, parser.ParseComments)
	if err != nil {
		return nil, errorf("%v", err)
	}
	m := &Model{Fset: fset, Name: name, Files: []*ast.File{file}}
	return m, m.typeCheck()
}

const tlaStub = `package tla
func Yield() {}
func Assume(cond bool) {}
func Old[T any](value T) T { return value }
func SetScheduler(hook func()) {}
`

// StdImporter gives the types of the standard library's packages, from
// their source. The website's playground, which has no Go installation,
// sets one that reads export data.
var StdImporter = func(fset *token.FileSet) types.Importer {
	return importer.ForCompiler(fset, "source", nil)
}

type modelImporter struct {
	fset     *token.FileSet
	fallback types.Importer
	tla      *types.Package
}

func (im *modelImporter) Import(path string) (*types.Package, error) {
	if path == TlaPath {
		if im.tla == nil {
			f, err := parser.ParseFile(im.fset, "tla_stub.go", tlaStub, 0)
			if err != nil {
				return nil, err
			}
			conf := types.Config{}
			pkg, err := conf.Check(TlaPath, im.fset, []*ast.File{f}, nil)
			if err != nil {
				return nil, err
			}
			im.tla = pkg
		}
		return im.tla, nil
	}
	return im.fallback.Import(path)
}

func (m *Model) typeCheck() error {
	m.Info = &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
		Implicits:  map[ast.Node]types.Object{},
		Instances:  map[*ast.Ident]types.Instance{},
	}
	var errs []string
	m.context = types.NewContext()
	conf := types.Config{
		Context:  m.context,
		Importer: &modelImporter{fset: m.Fset, fallback: StdImporter(m.Fset)},
		Error: func(err error) {
			if len(errs) < 10 {
				errs = append(errs, err.Error())
			}
		},
	}
	pkg, _ := conf.Check(m.Files[0].Name.Name, m.Fset, m.Files, m.Info)
	if len(errs) > 0 {
		return errorf("the model does not type-check:\n  %s", strings.Join(errs, "\n  "))
	}
	m.Pkg = pkg
	m.Selections = map[*ast.SelectorExpr]Selection{}
	for e, sel := range m.Info.Selections {
		m.Selections[e] = sel
	}
	m.wrapped = map[ast.Expr]bool{}
	m.instances = map[string]*ast.FuncDecl{}
	m.localTypes = map[*types.TypeName]string{}
	m.numberNodes()
	m.sourceNodes = len(m.Nodes)
	m.findTimeUse()
	return m.classify()
}

func (m *Model) numberNodes() {
	m.NodeIDs = map[ast.Node]int{}
	for _, f := range m.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			if n != nil {
				m.NodeIDs[n] = len(m.Nodes)
				m.Nodes = append(m.Nodes, n)
			}
			return true
		})
	}
}

// Directives reads the //tla: lines of a doc comment.
func Directives(doc *ast.CommentGroup) [][]string {
	if doc == nil {
		return nil
	}
	var out [][]string
	for _, c := range doc.List {
		text := strings.TrimSpace(strings.TrimPrefix(c.Text, "//"))
		if !strings.HasPrefix(text, "tla:") {
			continue
		}
		out = append(out, strings.Fields(strings.TrimPrefix(text, "tla:")))
	}
	return out
}

// Pos formats a position for messages.
func (m *Model) Pos(p token.Pos) string {
	pos := m.Fset.Position(p)
	return fmt.Sprintf("%s:%d", filepath.Base(pos.Filename), pos.Line)
}

func (m *Model) classify() error {
	m.Funcs = map[*types.Func]*ast.FuncDecl{}
	m.VarIndex = map[*types.Var]int{}
	m.Consts = map[*types.Named][]*types.Const{}
	byName := map[string]*ast.FuncDecl{}
	varDocs := map[*types.Var]*ast.CommentGroup{}
	var decls []*ast.FuncDecl
	for _, f := range m.Files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.Name == "init" {
					m.Inits = append(m.Inits, d)
					continue
				}
				if obj, ok := m.Info.Defs[d.Name].(*types.Func); ok {
					m.Funcs[obj] = d
				}
				if d.Recv == nil {
					byName[d.Name.Name] = d
					decls = append(decls, d)
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.ValueSpec:
						doc := s.Doc
						if doc == nil && len(d.Specs) == 1 {
							doc = d.Doc
						}
						for _, name := range s.Names {
							switch obj := m.Info.Defs[name].(type) {
							case *types.Var:
								varDocs[obj] = doc
							case *types.Const:
								if named, ok := obj.Type().(*types.Named); ok {
									m.Consts[named] = append(m.Consts[named], obj)
								}
							}
						}
					}
				}
			}
		}
	}

	// State: package-level variables, in initialization order.
	inits := map[*types.Var]ast.Expr{}
	for _, init := range m.Info.InitOrder {
		if len(init.Lhs) != 1 {
			return errorf("%s: a variable declaration with several names on one call is not supported", m.Pos(init.Rhs.Pos()))
		}
		inits[init.Lhs[0]] = init.Rhs
	}
	scope := m.Pkg.Scope()
	var vars []*types.Var
	for _, name := range scope.Names() {
		if v, ok := scope.Lookup(name).(*types.Var); ok {
			vars = append(vars, v)
		}
	}
	sort.Slice(vars, func(i, j int) bool { return vars[i].Pos() < vars[j].Pos() })
	for _, v := range vars {
		if v.Name() == "_" {
			continue
		}
		mv := &Var{Name: v.Name(), Obj: v, Init: inits[v], Index: len(m.Vars)}
		for _, d := range Directives(varDocs[v]) {
			switch d[0] {
			case "any":
				if mv.Init != nil {
					return errorf("%s: //tla:any on %s, which already has a value", m.Pos(v.Pos()), v.Name())
				}
				mv.IsAny = true
			default:
				return errorf("%s: unknown directive //tla:%s on a variable", m.Pos(v.Pos()), d[0])
			}
		}
		m.VarIndex[v] = mv.Index
		m.Vars = append(m.Vars, mv)
	}

	// Functions.
	for _, d := range decls {
		obj := m.Info.Defs[d.Name].(*types.Func)
		sig := obj.Type().(*types.Signature)
		dirs := Directives(d.Doc)
		name := d.Name.Name
		noParams := sig.Params().Len() == 0
		returnsBool := sig.Results().Len() == 1 && types.Identical(sig.Results().At(0).Type().Underlying(), types.Typ[types.Bool])
		role := ""
		fairness := Unfair
		var values = map[string][]string{}
		var prop *Property
		maxCalls := 0
		var expected []string
		for _, dir := range dirs {
			switch dir[0] {
			case "ignore":
				role = "ignore"
			case "fair":
				fairness = WeakFair
			case "strong_fair":
				fairness = StrongFair
			case "constraint", "always":
				role = dir[0]
			case string(Eventually), string(AlwaysEventually), string(EventuallyAlways):
				prop = &Property{Kind: PropertyKind(dir[0]), Name: name, Decl: d}
			case string(LeadsTo):
				if len(dir) != 2 {
					return errorf("%s: //tla:leads_to needs the name of one function", m.Pos(d.Pos()))
				}
				other := byName[dir[1]]
				if other == nil {
					return errorf("%s: //tla:leads_to names %s, which is not a function of the model", m.Pos(d.Pos()), dir[1])
				}
				prop = &Property{Kind: LeadsTo, Name: name, Decl: d, Other: other}
			case "max_calls":
				n := 0
				if len(dir) == 2 {
					n, _ = strconv.Atoi(dir[1])
				}
				if n <= 0 {
					return errorf("%s: write //tla:max_calls N, with N at least 1", m.Pos(d.Pos()))
				}
				maxCalls = n
			case "expected":
				if len(dir) < 2 {
					return errorf("%s: write //tla:expected ErrName...", m.Pos(d.Pos()))
				}
				for _, e := range dir[1:] {
					e = strings.TrimSuffix(e, ",")
					if err := m.CheckExpected(e); err != nil {
						return errorf("%s: //tla:expected: %v", m.Pos(d.Pos()), err)
					}
					expected = append(expected, e)
				}
			case "values":
				if len(dir) < 3 {
					return errorf("%s: write //tla:values <param> <value>, <value>...", m.Pos(d.Pos()))
				}
				src := strings.Join(dir[2:], " ")
				for _, part := range splitTopLevel(src) {
					if _, err := parser.ParseExpr(part); err != nil {
						return errorf("%s: //tla:values: %v", m.Pos(d.Pos()), err)
					}
					values[dir[1]] = append(values[dir[1]], part)
				}
			default:
				return errorf("%s: unknown directive //tla:%s", m.Pos(d.Pos()), dir[0])
			}
		}
		if role == "ignore" {
			continue
		}
		if sig.TypeParams() != nil && (ast.IsExported(name) || prop != nil || role != "") {
			// nothing says which types to check it with
			if len(dirs) > 0 {
				return errorf("%s: %s is generic, so it is neither an action nor a rule and takes no directives", m.Pos(d.Pos()), name)
			}
			m.Skipped = append(m.Skipped, Skipped{name, "it is generic, so it is neither an action nor a rule"})
			continue
		}
		boolRule := noParams && returnsBool
		switch {
		case prop != nil:
			if !boolRule {
				return errorf("%s: %s is a property, so it must take nothing and return a bool", m.Pos(d.Pos()), name)
			}
			if prop.Other != nil {
				osig := m.Info.Defs[prop.Other.Name].(*types.Func).Type().(*types.Signature)
				if osig.Params().Len() != 0 || osig.Results().Len() != 1 {
					return errorf("%s: %s, named by //tla:leads_to, must take nothing and return a bool", m.Pos(d.Pos()), prop.Other.Name.Name)
				}
			}
			m.Properties = append(m.Properties, prop)
		case role == "constraint" || role == "always":
			if !boolRule {
				return errorf("%s: //tla:%s needs a function that takes nothing and returns a bool", m.Pos(d.Pos()), role)
			}
			if role == "constraint" {
				m.Constraints = append(m.Constraints, &Rule{name, d})
			} else {
				m.StepRules = append(m.StepRules, &Rule{name, d})
			}
		case !ast.IsExported(name):
			if len(values) > 0 || maxCalls > 0 || expected != nil {
				return errorf("%s: %s has directives but is not exported, so it is not an action", m.Pos(d.Pos()), name)
			}
			if fairness != Unfair {
				// a function goroutines run: its goroutines are fair
				if m.GoFairness == nil {
					m.GoFairness = map[*ast.FuncDecl]Fairness{}
				}
				m.GoFairness[d] = fairness
			}
		case sig.Results().Len() == 0:
			a := &Action{Name: name, Decl: d, Fairness: fairness, MaxCalls: maxCalls, Expected: expected}
			for i := 0; i < sig.Params().Len(); i++ {
				p := sig.Params().At(i)
				if sig.Variadic() && i == sig.Params().Len()-1 {
					return errorf("%s: action %s: variadic parameters are not supported", m.Pos(d.Pos()), name)
				}
				a.Params = append(a.Params, Param{Name: p.Name(), Type: p.Type(), Values: values[p.Name()]})
				delete(values, p.Name())
			}
			for p := range values {
				return errorf("%s: //tla:values names %s, which is not a parameter of %s", m.Pos(d.Pos()), p, name)
			}
			m.Actions = append(m.Actions, a)
		case boolRule:
			if maxCalls > 0 || expected != nil {
				return errorf("%s: //tla:max_calls and //tla:expected are for actions; %s is a rule", m.Pos(d.Pos()), name)
			}
			if fairness != Unfair {
				return errorf("%s: //tla:fair is for actions; %s is a rule", m.Pos(d.Pos()), name)
			}
			m.Invariants = append(m.Invariants, &Rule{name, d})
		default:
			m.Skipped = append(m.Skipped, Skipped{name, "it returns a value, so it is neither an action nor a rule"})
		}
	}
	return nil
}

// CheckExpected checks that name is a package-level variable of type error.
func (m *Model) CheckExpected(name string) error {
	for _, v := range m.Vars {
		if v.Name == name {
			if !types.Identical(v.Obj.Type(), types.Universe.Lookup("error").Type()) {
				return fmt.Errorf("%s is not an error variable", name)
			}
			return nil
		}
	}
	return fmt.Errorf("%s is not a package-level error variable of the model", name)
}

// VarNamed returns the index of the state variable called name, or -1.
func (m *Model) VarNamed(name string) int {
	for _, v := range m.Vars {
		if v.Name == name {
			return v.Index
		}
	}
	return -1
}

// splitTopLevel splits "1, 2, T{1, 2}" at commas outside brackets.
func splitTopLevel(s string) []string {
	var out []string
	depth, start := 0, 0
	inString := false
	for i, r := range s {
		switch {
		case r == '"':
			inString = !inString
		case inString:
		case r == '(' || r == '{' || r == '[':
			depth++
		case r == ')' || r == '}' || r == ']':
			depth--
		case r == ',' && depth == 0:
			out = append(out, strings.TrimSpace(s[start:i]))
			start = i + 1
		}
	}
	if rest := strings.TrimSpace(s[start:]); rest != "" {
		out = append(out, rest)
	}
	return out
}

// IsTlaCall reports whether call is tla.<name>(...).
func (m *Model) IsTlaCall(call *ast.CallExpr, name string) bool {
	fun := call.Fun
	if ix, ok := fun.(*ast.IndexExpr); ok { // tla.Old[int](x)
		fun = ix.X
	}
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	pkg, ok := m.Info.Uses[id].(*types.PkgName)
	return ok && pkg.Imported().Path() == TlaPath
}

// readsClock are the functions of package time that read or wait on the
// clock. A model that uses only durations or zero times has no clock: time
// passing would change nothing it can see.
var readsClock = map[string]bool{"Now": true, "Since": true, "Until": true, "Sleep": true,
	"After": true, "NewTimer": true, "NewTicker": true, "Tick": true, "AfterFunc": true}

// findTimeUse finds the first call that reads the clock.
func (m *Model) findTimeUse() {
	for _, f := range m.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.GoStmt, *ast.SelectStmt, *ast.SendStmt, *ast.ChanType:
				if m.ChanUse == nil {
					m.ChanUse = n
				}
			case ast.Expr:
				if tv, ok := m.Info.Types[n]; ok && m.ChanUse == nil && tv.Type != nil {
					t := tv.Type
					if p, ok := t.(*types.Pointer); ok {
						t = p.Elem()
					}
					_, isChan := t.Underlying().(*types.Chan)
					named, _ := t.(*types.Named)
					isWG := named != nil && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "sync" && named.Obj().Name() == "WaitGroup"
					if isChan || isWG {
						m.ChanUse = n
					}
				}
			}
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok {
				pkg, ok := m.Info.Uses[id].(*types.PkgName)
				if ok && pkg.Imported().Path() == "time" && readsClock[sel.Sel.Name] && m.TimeUse == nil {
					m.TimeUse = sel
				}
			}
			return true
		})
	}
}

// IsTime reports whether t is time.Time.
func IsTime(t types.Type) bool {
	named, ok := t.(*types.Named)
	if !ok {
		return false
	}
	obj := named.Obj()
	return obj.Pkg() != nil && obj.Pkg().Path() == "time" && obj.Name() == "Time"
}

// IsMutex reports whether t is sync.Mutex.
func IsMutex(t types.Type) bool {
	named, ok := t.(*types.Named)
	if !ok {
		return false
	}
	obj := named.Obj()
	return obj.Pkg() != nil && obj.Pkg().Path() == "sync" && obj.Name() == "Mutex"
}
