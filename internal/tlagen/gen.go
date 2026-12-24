// Package tlagen translates a Go model into a TLA+ module and its TLC
// configuration.
//
// The translation follows the native engine step for step, so TLC finds
// exactly the states the native engine finds:
//
//   - each package variable is a TLA+ variable; calls in flight are kept in
//     a sequence `tasks` of records [id, act, args, pc, locals];
//   - an action is translated by symbolic execution: every path through its
//     statements becomes one IF branch, ending in the next values of the
//     variables, or in a pause at a tla.Yield or a mutex the call waits for;
//   - a call that changes nothing is not a step (vars' # vars);
//   - helper functions without effects become operators; helpers with
//     effects, called as statements, are inlined.
//
// Loops, defer, pointers and errors are not translated yet: the native
// engine checks those (Unsupported names the line).
package tlagen

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"sort"
	"strconv"
	"strings"

	"github.com/hunghg255/tla-go/internal/interp"
	"github.com/hunghg255/tla-go/internal/model"
)

// ModuleName is the name of the generated module.
const ModuleName = "TlaGoModel"

// Unsupported means the model uses Go the translation does not cover.
type Unsupported struct{ Pos, Msg string }

func (e *Unsupported) Error() string { return e.Pos + ": not translated to TLA+: " + e.Msg }

// Options of the translation.
type Options struct {
	MaxTasks      int
	CheckDeadlock bool
}

// Output is a generated module and its configuration.
type Output struct {
	Module string
	Config string
	Frame  string // a short outline: variables, Init, Next, rules
}

type gen struct {
	m       *model.Model
	in      *interp.Interp
	opts    Options
	ops     strings.Builder // helper operators, defined before use
	helpers map[*ast.FuncDecl]*helper
	fresh   int
	globals []string // TLA+ names of the package variables
	mutexes map[int]bool
}

type helper struct {
	name    string
	reads   []int // globals the helper reads, passed as extra arguments
	pending bool
}

func (g *gen) fail(n ast.Node, format string, args ...any) {
	panic(&Unsupported{g.m.Pos(n.Pos()), fmt.Sprintf(format, args...)})
}

var reserved = map[string]bool{
	"Len": true, "Seq": true, "Append": true, "Head": true, "Tail": true, "SubSeq": true, "SelectSeq": true,
	"Nat": true, "Int": true, "Real": true, "Cardinality": true, "IsFiniteSet": true, "Print": true, "PrintT": true,
	"Assert": true, "ToString": true, "JavaTime": true, "Any": true, "TLCGet": true, "TLCSet": true,
	"Permutations": true, "SortSeq": true, "RandomElement": true, "TLCEval": true, "Init": true, "Next": true,
	"Spec": true, "vars": true, "tasks": true, "calls": true, "core": true, "MaxTasks": true, "FreeId": true, "RemoveAt": true, "MapGet": true,
	"MapSet": true, "MapDel": true, "GoDiv": true, "GoMod": true, "Abs": true, "Changed": true, "Min": true, "Max": true,
}

func tlaName(name string) string {
	if reserved[name] || strings.HasPrefix(name, "_") {
		return name + "_"
	}
	return name
}

// Generate translates a model.
func Generate(m *model.Model, in *interp.Interp, opts Options) (out *Output, err error) {
	defer func() {
		if r := recover(); r != nil {
			if u, ok := r.(*Unsupported); ok {
				err = u
				return
			}
			if u, ok := r.(*interp.Unsupported); ok {
				err = &Unsupported{u.Pos, u.Msg}
				return
			}
			panic(r)
		}
	}()
	if opts.MaxTasks == 0 {
		opts.MaxTasks = 2
	}
	g := &gen{m: m, in: in, opts: opts, helpers: map[*ast.FuncDecl]*helper{}, mutexes: map[int]bool{}}
	if len(m.Inits) > 0 {
		g.fail(m.Inits[0], "func init (give the variables their first values with initializers)")
	}
	if m.ChanUse != nil {
		g.fail(m.ChanUse, "channels, select, go statements and WaitGroups (they run in the native engine only)")
	}
	if m.TimeUse != nil {
		g.fail(m.TimeUse, "package time (the logical clock runs in the native engine only)")
	}
	if n := firstRWMutex(m); n != nil {
		g.fail(n, "sync.RWMutex (it runs in the native engine only)")
	}
	for i, v := range m.Vars {
		at := &ast.Ident{NamePos: v.Obj.Pos(), Name: v.Name}
		if holds(v.Obj.Type(), isFunc, map[types.Type]bool{}) {
			g.fail(at, "function values (the variable %s holds a function)", v.Name)
		}
		if holds(v.Obj.Type(), types.IsInterface, map[types.Type]bool{}) {
			g.fail(at, "interfaces, error included (the variable %s holds one)", v.Name)
		}
		g.globals = append(g.globals, tlaName(v.Name))
		if model.IsMutex(v.Obj.Type()) {
			g.mutexes[i] = true
		}
	}
	return g.module(), nil
}

func isFunc(t types.Type) bool {
	_, ok := t.Underlying().(*types.Signature)
	return ok
}

// holds reports whether a value of type t is, or can have inside it, one of
// a type that is says yes to.
func holds(t types.Type, is func(types.Type) bool, seen map[types.Type]bool) bool {
	if seen[t] {
		return false
	}
	if is(t) {
		return true
	}
	seen[t] = true
	switch u := t.Underlying().(type) {
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if holds(u.Field(i).Type(), is, seen) {
				return true
			}
		}
	case *types.Slice:
		return holds(u.Elem(), is, seen)
	case *types.Array:
		return holds(u.Elem(), is, seen)
	case *types.Map:
		return holds(u.Key(), is, seen) || holds(u.Elem(), is, seen)
	case *types.Pointer:
		return holds(u.Elem(), is, seen)
	}
	return false
}

func (g *gen) newName(prefix string) string {
	g.fresh++
	return fmt.Sprintf("%s_%d", prefix, g.fresh)
}

// ---- values ----

func tlaString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func tlaInt(n int64) string {
	if n < 0 {
		return "(" + strconv.FormatInt(n, 10) + ")"
	}
	return strconv.FormatInt(n, 10)
}

// value writes an interpreter value as a TLA+ expression.
func (g *gen) value(at ast.Node, v interp.Value) string {
	switch v := v.(type) {
	case int64:
		return tlaInt(v)
	case bool:
		if v {
			return "TRUE"
		}
		return "FALSE"
	case string:
		return tlaString(v)
	case interp.SliceVal:
		return g.seq(at, interp.SliceElems(v))
	case *interp.ArrayVal:
		return g.seq(at, v.Elems)
	case *interp.MapObj:
		entries := v.SortedEntries()
		if len(entries) == 0 {
			return "<<>>"
		}
		parts := make([]string, len(entries))
		for i, e := range entries {
			parts[i] = "(" + g.value(at, e.Key) + " :> " + g.value(at, e.Val) + ")"
		}
		return "(" + strings.Join(parts, " @@ ") + ")"
	case *interp.StructVal:
		st := v.Type.Underlying().(*types.Struct)
		if st.NumFields() == 0 {
			return "<<>>"
		}
		parts := make([]string, st.NumFields())
		for i := range parts {
			parts[i] = tlaName(st.Field(i).Name()) + " |-> " + g.value(at, v.Fields[i])
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case *interp.MutexObj:
		if v.Held {
			return "TRUE"
		}
		return "FALSE"
	}
	g.fail(at, "the value %s", interp.Format(v))
	return ""
}

func (g *gen) seq(at ast.Node, elems []interp.Value) string {
	parts := make([]string, len(elems))
	for i, e := range elems {
		parts[i] = g.value(at, e)
	}
	return "<<" + strings.Join(parts, ", ") + ">>"
}

func (g *gen) zero(t types.Type, at ast.Node) string {
	return g.value(at, g.in.Zero(t, at))
}

func (g *gen) setOf(at ast.Node, vals []interp.Value) string {
	parts := make([]string, len(vals))
	for i, v := range vals {
		parts[i] = g.value(at, v)
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func (g *gen) hasMaxCalls() bool {
	for _, a := range g.m.Actions {
		if a.MaxCalls > 0 {
			return true
		}
	}
	return false
}

// ---- the module ----

const prelude = `GoDiv(a, b) == IF (a < 0) = (b < 0) THEN (IF a < 0 THEN -a ELSE a) \div (IF b < 0 THEN -b ELSE b)
                                ELSE -((IF a < 0 THEN -a ELSE a) \div (IF b < 0 THEN -b ELSE b))
GoMod(a, b) == a - b * GoDiv(a, b)
MapGet(m, k, z) == IF k \in DOMAIN m THEN m[k] ELSE z
MapSet(m, k, v) == [x \in DOMAIN m \cup {k} |-> IF x = k THEN v ELSE m[x]]
MapDel(m, k) == [x \in DOMAIN m \ {k} |-> m[x]]
FreeId(ts) == LET used == {ts[j].id : j \in 1..Len(ts)}
              IN CHOOSE i \in 1..(Len(ts) + 1) : i \notin used /\ \A k \in 1..(i - 1) : k \in used
RemoveAt(ts, i) == [j \in 1..(Len(ts) - 1) |-> IF j < i THEN ts[j] ELSE ts[j + 1]]
`

func (g *gen) module() *Output {
	var body strings.Builder
	var cfg strings.Builder
	allVars := append(append([]string{}, g.globals...), "tasks")
	if g.hasMaxCalls() {
		// calls counts the starts of each action with //tla:max_calls;
		// core is everything else, to tell whether a call was a step.
		fmt.Fprintf(&body, "VARIABLES %s, calls\n", strings.Join(allVars, ", "))
		fmt.Fprintf(&body, "core == <<%s>>\n", strings.Join(allVars, ", "))
		allVars = append(allVars, "calls")
	} else {
		fmt.Fprintf(&body, "VARIABLES %s\n", strings.Join(allVars, ", "))
	}
	fmt.Fprintf(&body, "vars == <<%s>>\n\n", strings.Join(allVars, ", "))
	fmt.Fprintf(&body, "MaxTasks == %d\n\n", g.opts.MaxTasks)

	// Init
	var init []string
	initialized := map[int]bool{}
	for _, v := range g.m.Vars {
		if v.IsAny {
			init = append(init, fmt.Sprintf("%s \\in %s", g.globals[v.Index], g.setOf(g.declNode(v), g.in.Domain(v.Obj.Type(), g.declNode(v)))))
			initialized[v.Index] = true
		}
	}
	for _, v := range g.m.Vars {
		if !v.IsAny && v.Init == nil {
			init = append(init, fmt.Sprintf("%s = %s", g.globals[v.Index], g.zero(v.Obj.Type(), g.declNode(v))))
		}
	}
	for _, ini := range g.m.Info.InitOrder {
		idx, ok := g.m.VarIndex[ini.Lhs[0]]
		if !ok {
			continue
		}
		e := newEnv(g, false)
		init = append(init, fmt.Sprintf("%s = %s", g.globals[idx], g.expr(ini.Rhs, e)))
	}
	init = append(init, "tasks = <<>>")
	if g.hasMaxCalls() {
		var fields []string
		for _, a := range g.m.Actions {
			if a.MaxCalls > 0 {
				fields = append(fields, tlaName(a.Name)+" |-> 0")
			}
		}
		init = append(init, "calls = ["+strings.Join(fields, ", ")+"]")
	}
	initText := "Init ==\n  /\\ " + strings.Join(init, "\n  /\\ ") + "\n\n"

	// Actions
	var actions strings.Builder
	var next []string
	var fairness []string
	for ai, a := range g.m.Actions {
		start, resumes, argSet, params := g.action(ai, a)
		actions.WriteString(start)
		actions.WriteString(resumes)
		quant := ""
		if len(params) > 0 {
			quant = fmt.Sprintf("\\E args \\in %s : ", argSet)
		}
		call := fmt.Sprintf("%s_Start(args)", tlaName(a.Name))
		resume := fmt.Sprintf("%s_Resume(args)", tlaName(a.Name))
		if len(params) == 0 {
			call = fmt.Sprintf("%s_Start(<<>>)", tlaName(a.Name))
			resume = fmt.Sprintf("%s_Resume(<<>>)", tlaName(a.Name))
		}
		next = append(next, quant+call, quant+resume)
		if a.Fairness != model.Unfair {
			kind := "WF_vars"
			if a.Fairness == model.StrongFair {
				kind = "SF_vars"
			}
			if len(params) > 0 {
				fairness = append(fairness, fmt.Sprintf("\\A args \\in %s : %s(%s_Start(args))", argSet, kind, tlaName(a.Name)))
				fairness = append(fairness, fmt.Sprintf("\\A args \\in %s : %s(%s_Resume(args))", argSet, kind, tlaName(a.Name)))
			} else {
				fairness = append(fairness, fmt.Sprintf("%s(%s)", kind, call), fmt.Sprintf("%s(%s)", kind, resume))
			}
		}
	}
	nextText := "Next ==\n  \\/ " + strings.Join(next, "\n  \\/ ") + "\n\n"
	if len(next) == 0 {
		nextText = "Next == FALSE\n\n"
	}
	specText := "Spec == Init /\\ [][Next]_vars"
	for _, f := range fairness {
		specText += "\n        /\\ " + f
	}
	specText += "\n\n"

	// Rules
	var rules strings.Builder
	var invariants, properties, constraints []string
	for _, r := range g.m.Invariants {
		fmt.Fprintf(&rules, "%s == %s\n", tlaName(r.Name), g.rule(r.Decl, false))
		invariants = append(invariants, tlaName(r.Name))
	}
	for _, r := range g.m.Constraints {
		fmt.Fprintf(&rules, "%s == %s\n", tlaName(r.Name), g.rule(r.Decl, false))
		constraints = append(constraints, tlaName(r.Name))
	}
	for _, r := range g.m.StepRules {
		fmt.Fprintf(&rules, "%s_Step == %s\n", tlaName(r.Name), g.rule(r.Decl, true))
		fmt.Fprintf(&rules, "%s == [][%s_Step]_vars\n", tlaName(r.Name), tlaName(r.Name))
		properties = append(properties, tlaName(r.Name))
	}
	for _, p := range g.m.Properties {
		name := tlaName(p.Name)
		fmt.Fprintf(&rules, "%s_Holds == %s\n", name, g.rule(p.Decl, false))
		var formula string
		switch p.Kind {
		case model.Eventually:
			formula = "<>" + name + "_Holds"
		case model.AlwaysEventually:
			formula = "[]<>" + name + "_Holds"
		case model.EventuallyAlways:
			formula = "<>[]" + name + "_Holds"
		case model.LeadsTo:
			other := tlaName(p.Other.Name.Name) + "_Target"
			fmt.Fprintf(&rules, "%s == %s\n", other, g.rule(p.Other, false))
			formula = name + "_Holds ~> " + other
		}
		fmt.Fprintf(&rules, "%s == %s\n", name, formula)
		properties = append(properties, name)
	}

	var mod strings.Builder
	fmt.Fprintf(&mod, "---- MODULE %s ----\n", ModuleName)
	fmt.Fprintf(&mod, "\\* Generated by tla-go from %s. Do not edit.\n", g.m.Name)
	mod.WriteString("EXTENDS Integers, Sequences, FiniteSets, TLC\n\n")
	mod.WriteString(prelude)
	mod.WriteString("\n")
	mod.WriteString(body.String())
	if g.ops.Len() > 0 {
		mod.WriteString(g.ops.String())
		mod.WriteString("\n")
	}
	mod.WriteString(initText)
	mod.WriteString(actions.String())
	mod.WriteString(nextText)
	mod.WriteString(specText)
	mod.WriteString(rules.String())
	mod.WriteString("====\n")

	cfg.WriteString("SPECIFICATION Spec\n")
	if len(invariants) > 0 {
		cfg.WriteString("INVARIANTS\n")
		for _, i := range invariants {
			cfg.WriteString("  " + i + "\n")
		}
	}
	if len(properties) > 0 {
		cfg.WriteString("PROPERTIES\n")
		for _, p := range properties {
			cfg.WriteString("  " + p + "\n")
		}
	}
	if len(constraints) > 0 {
		cfg.WriteString("CONSTRAINTS\n")
		for _, c := range constraints {
			cfg.WriteString("  " + c + "\n")
		}
	}
	if g.opts.CheckDeadlock {
		cfg.WriteString("CHECK_DEADLOCK TRUE\n")
	} else {
		cfg.WriteString("CHECK_DEADLOCK FALSE\n")
	}

	var frame strings.Builder
	fmt.Fprintf(&frame, "---- MODULE Frame ----\n")
	fmt.Fprintf(&frame, "VARIABLES %s\n", strings.Join(allVars, ", "))
	frame.WriteString(initText)
	frame.WriteString(nextText)
	frame.WriteString(specText)
	frame.WriteString("====\n")
	frame.WriteString(cfg.String())
	return &Output{Module: mod.String(), Config: cfg.String(), Frame: frame.String()}
}

func (g *gen) declNode(v *model.Var) ast.Node {
	if v.Init != nil {
		return v.Init
	}
	return &ast.Ident{NamePos: v.Obj.Pos(), Name: v.Name}
}

// ---- rules: functions without effects, as expressions ----

func indent(s string) string { return strings.ReplaceAll(s, "\n", "\n    ") }

// switchToIf rewrites a switch without fallthrough as an if chain.
func switchToIf(s *ast.SwitchStmt) ast.Stmt {
	var first *ast.IfStmt
	var last *ast.IfStmt
	var def *ast.CaseClause
	for _, c := range s.Body.List {
		cc := c.(*ast.CaseClause)
		if cc.List == nil {
			def = cc
			continue
		}
		var cond ast.Expr
		for _, x := range cc.List {
			var one ast.Expr = x
			if s.Tag != nil {
				one = &ast.BinaryExpr{X: s.Tag, Op: token.EQL, Y: x, OpPos: x.Pos()}
			}
			if cond == nil {
				cond = one
			} else {
				cond = &ast.BinaryExpr{X: cond, Op: token.LOR, Y: one, OpPos: x.Pos()}
			}
		}
		node := &ast.IfStmt{If: cc.Pos(), Cond: cond, Body: &ast.BlockStmt{List: cc.Body, Lbrace: cc.Pos()}}
		if first == nil {
			first = node
		} else {
			last.Else = node
		}
		last = node
	}
	if def != nil {
		block := &ast.BlockStmt{List: def.Body, Lbrace: def.Pos()}
		if first == nil {
			return block
		}
		last.Else = block
	}
	if first == nil {
		return &ast.EmptyStmt{Semicolon: s.Pos()}
	}
	if s.Init != nil {
		return &ast.BlockStmt{List: []ast.Stmt{s.Init, first}, Lbrace: s.Pos()}
	}
	return first
}

// ---- environments ----

// env maps names to the TLA+ expressions that hold their current values.
// Each block has its own env; all envs of one path share one pathState,
// which holds the package variables.
type env struct {
	g       *gen
	parent  *env
	locals  map[string]string
	order   []string
	ps      *pathState
	aliases map[string]aliasRef
	step    bool // a step rule: globals are primed, tla.Old unprimes
	old     bool // inside tla.Old
}

func (e *env) alias(name string, expr ast.Expr, target *env) {
	if e.aliases == nil {
		e.aliases = map[string]aliasRef{}
	}
	e.aliases[name] = aliasRef{expr, target}
}

func (e *env) lookupAlias(name string) (aliasRef, bool) {
	for x := e; x != nil; x = x.parent {
		if _, ok := x.locals[name]; ok {
			return aliasRef{}, false
		}
		if a, ok := x.aliases[name]; ok {
			return a, true
		}
	}
	return aliasRef{}, false
}

type pathState struct {
	globals []string
	defers  []int // mutexes to unlock when the action ends (defer mu.Unlock())
}

// aliasRef makes a name stand for an expression of another scope: the
// pointer receiver of an inlined method.
type aliasRef struct {
	expr ast.Expr
	env  *env
}

func newEnv(g *gen, step bool) *env {
	e := &env{g: g, locals: map[string]string{}, step: step, ps: &pathState{}}
	for _, name := range g.globals {
		if step {
			e.ps.globals = append(e.ps.globals, name+"'")
		} else {
			e.ps.globals = append(e.ps.globals, name)
		}
	}
	return e
}

func (e *env) child() *env {
	return &env{g: e.g, parent: e, locals: map[string]string{}, ps: e.ps, step: e.step, old: e.old}
}

// cloneChain copies an environment chain onto a new pathState, recording
// in memo which copy each env became, so two branches can diverge.
func (e *env) cloneChain(ps *pathState, memo map[*env]*env) *env {
	if e == nil {
		return nil
	}
	if c, ok := memo[e]; ok {
		return c
	}
	out := &env{g: e.g, parent: e.parent.cloneChain(ps, memo), locals: map[string]string{}, ps: ps, step: e.step, old: e.old}
	for k, v := range e.locals {
		out.locals[k] = v
	}
	out.order = append([]string{}, e.order...)
	memo[e] = out
	for k, a := range e.aliases {
		out.alias(k, a.expr, a.env.cloneChain(ps, memo))
	}
	return out
}

func (e *env) lookup(name string) (string, bool) {
	for x := e; x != nil; x = x.parent {
		if v, ok := x.locals[name]; ok {
			return v, true
		}
	}
	return "", false
}

func (e *env) define(name, value string) {
	if _, ok := e.locals[name]; !ok {
		e.order = append(e.order, name)
	}
	e.locals[name] = value
}

func (e *env) set(name, value string) {
	for x := e; x != nil; x = x.parent {
		if _, ok := x.locals[name]; ok {
			x.locals[name] = value
			return
		}
	}
	e.define(name, value)
}

func (e *env) isGlobal(id *ast.Ident) bool {
	if v, ok := e.g.m.Info.ObjectOf(id).(*types.Var); ok {
		_, global := e.g.m.VarIndex[v]
		return global
	}
	return false
}

// live lists, outermost scope first, the locals in scope and their values.
func (e *env) live() (names, values []string) {
	var chain []*env
	for x := e; x != nil; x = x.parent {
		chain = append(chain, x)
	}
	seen := map[string]bool{}
	for i := len(chain) - 1; i >= 0; i-- {
		for _, n := range chain[i].order {
			if seen[n] {
				continue
			}
			seen[n] = true
			v, _ := e.lookup(n)
			names = append(names, n)
			values = append(values, v)
		}
	}
	return
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// firstRWMutex returns the first expression of type sync.RWMutex or
// *sync.RWMutex, or nil.
func firstRWMutex(m *model.Model) ast.Node {
	var found ast.Node
	for _, f := range m.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			e, ok := n.(ast.Expr)
			if !ok || found != nil {
				return found == nil
			}
			tv, ok := m.Info.Types[e]
			if !ok || tv.Type == nil {
				return true
			}
			t := tv.Type
			if p, ok := t.(*types.Pointer); ok {
				t = p.Elem()
			}
			if named, ok := t.(*types.Named); ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "sync" && named.Obj().Name() == "RWMutex" {
				found = e
			}
			return true
		})
	}
	return found
}
