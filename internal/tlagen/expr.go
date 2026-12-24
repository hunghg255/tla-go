package tlagen

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"math"
	"strings"

	"github.com/hunghg255/tla-go/internal/model"
)

func (g *gen) typeOf(e ast.Expr) types.Type {
	if tv, ok := g.m.Info.Types[e]; ok {
		return tv.Type
	}
	if id, ok := e.(*ast.Ident); ok {
		if obj := g.m.Info.ObjectOf(id); obj != nil {
			return obj.Type()
		}
	}
	return nil
}

func (g *gen) constant(tv types.TypeAndValue, at ast.Node) string {
	v := tv.Value
	switch v.Kind() {
	case constant.Bool:
		if constant.BoolVal(v) {
			return "TRUE"
		}
		return "FALSE"
	case constant.String:
		return tlaString(constant.StringVal(v))
	case constant.Int:
		if b, ok := tv.Type.Underlying().(*types.Basic); ok && b.Info()&types.IsFloat != 0 {
			g.fail(at, "floating-point numbers")
		}
		if i, ok := constant.Int64Val(v); ok && i >= math.MinInt32 && i <= math.MaxInt32 {
			return tlaInt(i)
		}
		g.fail(at, "the constant %s (TLC's integers are 32 bits)", v)
		return ""
	}
	g.fail(at, "the constant %s", v)
	return ""
}

func isString(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}

// expr translates an expression without effects.
func (g *gen) expr(e ast.Expr, en *env) string {
	if tv, ok := g.m.Info.Types[e]; ok && tv.Value != nil {
		return g.constant(tv, e)
	}
	if t := g.typeOf(e); t != nil {
		if isFunc(t) {
			g.fail(e, "function values (a function used without calling it)")
		}
		if holds(t, types.IsInterface, map[types.Type]bool{}) {
			// TLA+ has no types: 1 and int8(1) would be equal in an interface
			g.fail(e, "interfaces, error included")
		}
	}
	switch e := e.(type) {
	case *ast.ParenExpr:
		return g.expr(e.X, en)
	case *ast.Ident:
		switch obj := g.m.Info.ObjectOf(e).(type) {
		case *types.Nil:
			return "<<>>"
		case *types.Var:
			if idx, ok := g.m.VarIndex[obj]; ok {
				if en.old {
					return g.globals[idx]
				}
				return en.ps.globals[idx]
			}
			if a, ok := en.lookupAlias(e.Name); ok {
				return g.expr(a.expr, a.env)
			}
			if v, ok := en.lookup(e.Name); ok {
				return v
			}
		}
		g.fail(e, "the name %s", e.Name)
	case *ast.BinaryExpr:
		x, y := g.expr(e.X, en), g.expr(e.Y, en)
		xt := g.typeOf(e.X)
		switch e.Op {
		case token.ADD:
			if isString(xt) {
				return "(" + x + " \\o " + y + ")"
			}
			return "(" + x + " + " + y + ")"
		case token.SUB:
			return "(" + x + " - " + y + ")"
		case token.MUL:
			return "(" + x + " * " + y + ")"
		case token.QUO:
			if b, ok := xt.Underlying().(*types.Basic); ok && b.Info()&types.IsFloat != 0 {
				g.fail(e, "floating-point division")
			}
			return "GoDiv(" + x + ", " + y + ")"
		case token.REM:
			return "GoMod(" + x + ", " + y + ")"
		case token.EQL:
			return "(" + x + " = " + y + ")"
		case token.NEQ:
			return "(" + x + " # " + y + ")"
		case token.LSS, token.LEQ, token.GTR, token.GEQ:
			if isString(xt) {
				g.fail(e, "ordering strings")
			}
			op := map[token.Token]string{token.LSS: "<", token.LEQ: "<=", token.GTR: ">", token.GEQ: ">="}[e.Op]
			return "(" + x + " " + op + " " + y + ")"
		case token.LAND:
			return "(" + x + " /\\ " + y + ")"
		case token.LOR:
			return "(" + x + " \\/ " + y + ")"
		}
		g.fail(e, "the operator %s", e.Op)
	case *ast.UnaryExpr:
		switch e.Op {
		case token.NOT:
			return "~(" + g.expr(e.X, en) + ")"
		case token.SUB:
			return "(-" + g.expr(e.X, en) + ")"
		case token.ADD:
			return g.expr(e.X, en)
		}
		g.fail(e, "the operator %s", e.Op)
	case *ast.SelectorExpr:
		sel, ok := g.m.Selections[e]
		if !ok || sel.Kind() != types.FieldVal {
			g.fail(e, "%s", e.Sel.Name)
		}
		x := g.expr(e.X, en)
		t := g.typeOf(e.X)
		for n, idx := range sel.Index() {
			if p, isPtr := t.Underlying().(*types.Pointer); isPtr {
				if n > 0 || !g.isAlias(e.X, en) {
					g.fail(e, "pointers")
				}
				t = p.Elem()
			}
			st := t.Underlying().(*types.Struct)
			f := st.Field(idx)
			x = x + "." + tlaName(f.Name())
			t = f.Type()
		}
		return x
	case *ast.IndexExpr:
		x := g.expr(e.X, en)
		k := g.expr(e.Index, en)
		switch u := g.typeOf(e.X).Underlying().(type) {
		case *types.Map:
			return "MapGet(" + x + ", " + k + ", " + g.zero(u.Elem(), e) + ")"
		case *types.Slice, *types.Array:
			return x + "[(" + k + ") + 1]"
		}
		g.fail(e, "indexing %s", g.typeOf(e.X))
	case *ast.SliceExpr:
		if e.Slice3 {
			g.fail(e, "three-index slices")
		}
		if _, ok := g.typeOf(e.X).Underlying().(*types.Slice); !ok {
			g.fail(e, "slicing %s", g.typeOf(e.X))
		}
		x := g.expr(e.X, en)
		lo, hi := "0", "Len("+x+")"
		if e.Low != nil {
			lo = g.expr(e.Low, en)
		}
		if e.High != nil {
			hi = g.expr(e.High, en)
		}
		return "SubSeq(" + x + ", (" + lo + ") + 1, " + hi + ")"
	case *ast.CompositeLit:
		return g.compositeLit(e, g.typeOf(e), en)
	case *ast.CallExpr:
		return g.callExpr(e, en)
	}
	g.fail(e, "the expression %T", e)
	return ""
}

func (g *gen) compositeLit(e *ast.CompositeLit, t types.Type, en *env) string {
	elem := func(x ast.Expr, et types.Type) string {
		if lit, ok := x.(*ast.CompositeLit); ok && lit.Type == nil {
			return g.compositeLit(lit, et, en)
		}
		return g.expr(x, en)
	}
	switch u := t.Underlying().(type) {
	case *types.Struct:
		fields := make([]string, u.NumFields())
		for i := range fields {
			fields[i] = g.zero(u.Field(i).Type(), e)
		}
		for i, elt := range e.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				name := kv.Key.(*ast.Ident).Name
				for j := 0; j < u.NumFields(); j++ {
					if u.Field(j).Name() == name {
						fields[j] = elem(kv.Value, u.Field(j).Type())
					}
				}
				continue
			}
			fields[i] = elem(elt, u.Field(i).Type())
		}
		if len(fields) == 0 {
			return "<<>>"
		}
		parts := make([]string, len(fields))
		for i := range fields {
			parts[i] = tlaName(u.Field(i).Name()) + " |-> " + fields[i]
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case *types.Slice, *types.Array:
		var et types.Type
		n := 0
		if s, ok := u.(*types.Slice); ok {
			et = s.Elem()
		} else {
			et = u.(*types.Array).Elem()
			n = int(u.(*types.Array).Len())
		}
		var parts []string
		for _, elt := range e.Elts {
			if _, ok := elt.(*ast.KeyValueExpr); ok {
				g.fail(elt, "indexed elements in a slice literal")
			}
			parts = append(parts, elem(elt, et))
		}
		for len(parts) < n {
			parts = append(parts, g.zero(et, e))
		}
		return "<<" + strings.Join(parts, ", ") + ">>"
	case *types.Map:
		if len(e.Elts) == 0 {
			return "<<>>"
		}
		var parts []string
		for _, elt := range e.Elts {
			kv := elt.(*ast.KeyValueExpr)
			parts = append(parts, "("+elem(kv.Key, u.Key())+" :> "+elem(kv.Value, u.Elem())+")")
		}
		return "(" + strings.Join(parts, " @@ ") + ")"
	}
	g.fail(e, "composite literals of type %s", t)
	return ""
}

func (g *gen) callExpr(call *ast.CallExpr, en *env) string {
	if tv, ok := g.m.Info.Types[call.Fun]; ok && tv.IsType() {
		from := g.typeOf(call.Args[0])
		if isString(tv.Type) && !isString(from) {
			g.fail(call, "converting to a string")
		}
		if b, ok := tv.Type.Underlying().(*types.Basic); ok && b.Info()&types.IsFloat != 0 {
			g.fail(call, "floating-point numbers")
		}
		return g.expr(call.Args[0], en)
	}
	if decl, _ := g.userFunc(call); decl != nil {
		return g.helperCall(call, decl, en)
	}
	fun := ast.Unparen(call.Fun)
	switch f := fun.(type) {
	case *ast.Ident:
		if obj, ok := g.m.Info.Uses[f].(*types.Builtin); ok {
			return g.builtin(call, obj.Name(), en)
		}
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok {
			if pkg, ok := g.m.Info.Uses[id].(*types.PkgName); ok && pkg.Imported().Path() == model.TlaPath && f.Sel.Name == "Old" {
				if !en.step {
					g.fail(call, "tla.Old outside a //tla:always rule")
				}
				old := *en
				old.old = true
				return g.expr(call.Args[0], &old)
			}
		}
	case *ast.IndexExpr:
		if sel, ok := f.X.(*ast.SelectorExpr); ok && sel.Sel.Name == "Old" {
			if !en.step {
				g.fail(call, "tla.Old outside a //tla:always rule")
			}
			old := *en
			old.old = true
			return g.expr(call.Args[0], &old)
		}
	}
	if t := g.typeOf(call.Fun); t != nil {
		if _, ok := t.Underlying().(*types.Signature); ok {
			g.fail(call, "calling a function value")
		}
	}
	g.fail(call, "this call")
	return ""
}

func (g *gen) builtin(call *ast.CallExpr, name string, en *env) string {
	switch name {
	case "len":
		x := g.expr(call.Args[0], en)
		switch g.typeOf(call.Args[0]).Underlying().(type) {
		case *types.Map:
			return "Cardinality(DOMAIN " + x + ")"
		case *types.Slice, *types.Array:
			return "Len(" + x + ")"
		}
		g.fail(call, "len of %s", g.typeOf(call.Args[0]))
	case "append":
		x := g.expr(call.Args[0], en)
		if call.Ellipsis.IsValid() {
			if isString(g.typeOf(call.Args[1])) {
				g.fail(call, "appending a string to a byte slice")
			}
			return "(" + x + " \\o " + g.expr(call.Args[1], en) + ")"
		}
		et := g.typeOf(call).Underlying().(*types.Slice).Elem()
		var parts []string
		for _, a := range call.Args[1:] {
			if lit, ok := a.(*ast.CompositeLit); ok && lit.Type == nil {
				parts = append(parts, g.compositeLit(lit, et, en))
			} else {
				parts = append(parts, g.expr(a, en))
			}
		}
		if len(parts) == 0 {
			return x
		}
		return "(" + x + " \\o <<" + strings.Join(parts, ", ") + ">>)"
	case "min", "max":
		out := g.expr(call.Args[0], en)
		op := "<"
		if name == "max" {
			op = ">"
		}
		for _, a := range call.Args[1:] {
			y := g.expr(a, en)
			name := g.newName("m")
			out = fmt.Sprintf("(LET %s == %s IN IF %s %s %s THEN %s ELSE %s)", name, out, y, op, name, y, name)
		}
		return out
	case "make":
		t := g.m.Info.Types[call.Args[0]].Type
		switch u := t.Underlying().(type) {
		case *types.Map:
			return "<<>>"
		case *types.Slice:
			if len(call.Args) == 1 {
				return "<<>>"
			}
			n := g.expr(call.Args[1], en)
			return "[i_ \\in 1..(" + n + ") |-> " + g.zero(u.Elem(), call) + "]"
		}
	}
	g.fail(call, "the builtin %s here", name)
	return ""
}

// helperCall calls a function without effects as an operator. The
// package variables are passed in, since the caller may have changed them.
func (g *gen) helperCall(call *ast.CallExpr, decl *ast.FuncDecl, en *env) string {
	h := g.helper(decl)
	var args []string
	if _, recv := g.userFunc(call); recv != nil {
		args = append(args, g.expr(recv, en))
	}
	for _, a := range call.Args {
		args = append(args, g.expr(a, en))
	}
	if len(call.Args) == 1 {
		if sig, ok := g.typeOf(call.Args[0]).(*types.Tuple); ok && sig.Len() > 1 {
			g.fail(call, "passing several results as arguments")
		}
	}
	for i := range g.globals {
		if en.old {
			args = append(args, g.globals[i])
		} else {
			args = append(args, en.ps.globals[i])
		}
	}
	if len(args) == 0 {
		return h.name
	}
	return h.name + "(" + strings.Join(args, ", ") + ")"
}

func (g *gen) helper(decl *ast.FuncDecl) *helper {
	if h, ok := g.helpers[decl]; ok {
		return h
	}
	sig := g.m.Info.Defs[decl.Name].Type().(*types.Signature)
	if sig.Results().Len() == 0 {
		g.fail(decl, "%s returns nothing, so it cannot be used in an expression", decl.Name.Name)
	}
	if sig.Variadic() {
		g.fail(decl, "variadic functions")
	}
	h := &helper{name: "F_" + decl.Name.Name}
	if decl.Recv != nil {
		if _, isPtr := sig.Recv().Type().(*types.Pointer); isPtr {
			g.fail(decl, "a method with a pointer receiver used in an expression")
		}
		h.name = "M_" + strings.TrimPrefix(types.TypeString(sig.Recv().Type(), func(*types.Package) string { return "" }), "*") + "_" + decl.Name.Name
	}
	if g.m.IsInstance(decl) { // one helper for each copy of a generic function
		h.name = fmt.Sprintf("I%d_%s", len(g.helpers), decl.Name.Name)
	}
	g.helpers[decl] = h
	en := &env{g: g, locals: map[string]string{}, ps: &pathState{}}
	var params []string
	if decl.Recv != nil && len(decl.Recv.List[0].Names) > 0 {
		params = append(params, "p_recv")
		en.define(decl.Recv.List[0].Names[0].Name, "p_recv")
	}
	for i := 0; i < sig.Params().Len(); i++ {
		p := "p_" + sig.Params().At(i).Name()
		params = append(params, p)
		en.define(sig.Params().At(i).Name(), p)
	}
	for _, name := range g.globals {
		params = append(params, "G_"+name)
		en.ps.globals = append(en.ps.globals, "G_"+name)
	}
	body := g.translate([]frame{{stmts: decl.Body.List, env: en}}, g.valueKont(decl))
	head := h.name
	if len(params) > 0 {
		head += "(" + strings.Join(params, ", ") + ")"
		underscores := make([]string, len(params))
		for i := range underscores {
			underscores[i] = "_"
		}
		fmt.Fprintf(&g.ops, "RECURSIVE %s(%s)\n", h.name, strings.Join(underscores, ", "))
	}
	fmt.Fprintf(&g.ops, "%s ==\n    %s\n", head, indent(body))
	return h
}

// assignments calls emit for each variable an assignment statement sets,
// with the TLA+ expression of its new value. A compound target such as
// m[k].f is turned into a new value of the whole variable m.
func (g *gen) assignments(s ast.Stmt, en *env, emit func(target ast.Expr, tenv *env, value string)) {
	switch s := s.(type) {
	case *ast.IncDecStmt:
		op := "+"
		if s.Tok == token.DEC {
			op = "-"
		}
		g.assignTo(s.X, "("+g.expr(s.X, en)+" "+op+" 1)", en, emit)
	case *ast.AssignStmt:
		if op, ok := map[token.Token]token.Token{
			token.ADD_ASSIGN: token.ADD, token.SUB_ASSIGN: token.SUB, token.MUL_ASSIGN: token.MUL,
			token.QUO_ASSIGN: token.QUO, token.REM_ASSIGN: token.REM}[s.Tok]; ok {
			v := g.expr(&ast.BinaryExpr{X: s.Lhs[0], Op: op, Y: s.Rhs[0], OpPos: s.Pos()}, en)
			g.assignTo(s.Lhs[0], v, en, emit)
			return
		}
		if s.Tok != token.ASSIGN && s.Tok != token.DEFINE {
			g.fail(s, "the assignment %s", s.Tok)
		}
		vals := g.values(s, s.Rhs, len(s.Lhs), en)
		for i, l := range s.Lhs {
			if id, ok := l.(*ast.Ident); ok && id.Name == "_" {
				continue
			}
			if s.Tok == token.DEFINE {
				if id := l.(*ast.Ident); g.m.Info.Defs[id] != nil {
					emit(&defineTarget{id}, en, vals[i])
					continue
				}
			}
			g.assignTo(l, vals[i], en, emit)
		}
	case *ast.DeclStmt:
		gd := s.Decl.(*ast.GenDecl)
		if gd.Tok != token.VAR {
			return
		}
		for _, spec := range gd.Specs {
			vs := spec.(*ast.ValueSpec)
			vals := g.values(s, vs.Values, len(vs.Names), en)
			for i, n := range vs.Names {
				if n.Name == "_" {
					continue
				}
				v := ""
				if i < len(vals) {
					v = vals[i]
				} else {
					v = g.zero(g.m.Info.Defs[n].Type(), n)
				}
				emit(&defineTarget{n}, en, v)
			}
		}
	default:
		g.fail(s, "the statement %T", s)
	}
}

// values translates the right side of an assignment to n variables.
func (g *gen) values(s ast.Stmt, rhs []ast.Expr, n int, en *env) (vals []string) {
	if n > 1 && len(rhs) == 1 {
		if ix, ok := ast.Unparen(rhs[0]).(*ast.IndexExpr); ok { // v, ok = m[k]
			return []string{g.expr(ix, en), "(" + g.expr(ix.Index, en) + " \\in DOMAIN " + g.expr(ix.X, en) + ")"}
		}
		tup, ok := g.typeOf(rhs[0]).(*types.Tuple)
		if !ok {
			g.fail(s, "assigning several results")
		}
		t := g.expr(rhs[0], en)
		for i := 0; i < tup.Len(); i++ {
			vals = append(vals, fmt.Sprintf("(%s)[%d]", t, i+1))
		}
		return vals
	}
	for _, r := range rhs {
		vals = append(vals, g.expr(r, en))
	}
	return vals
}

// defineTarget marks a new local variable (:= or var).
type defineTarget struct{ *ast.Ident }

func (g *gen) assignTo(l ast.Expr, value string, en *env, emit func(ast.Expr, *env, string)) {
	switch l := l.(type) {
	case *ast.ParenExpr:
		g.assignTo(l.X, value, en, emit)
	case *ast.Ident:
		if a, ok := en.lookupAlias(l.Name); ok {
			g.assignTo(a.expr, value, a.env, emit)
			return
		}
		emit(l, en, value)
	case *ast.IndexExpr:
		x := g.expr(l.X, en)
		k := g.expr(l.Index, en)
		switch g.typeOf(l.X).Underlying().(type) {
		case *types.Map:
			g.checkShared(l, en)
			g.assignTo(l.X, "MapSet("+x+", "+k+", "+value+")", en, emit)
		case *types.Slice, *types.Array:
			if _, isSlice := g.typeOf(l.X).Underlying().(*types.Slice); isSlice {
				g.checkShared(l, en)
			}
			g.assignTo(l.X, "["+x+" EXCEPT ![("+k+") + 1] = "+value+"]", en, emit)
		default:
			g.fail(l, "assigning into %s", g.typeOf(l.X))
		}
	case *ast.SelectorExpr:
		sel, ok := g.m.Selections[l]
		if !ok || sel.Kind() != types.FieldVal || len(sel.Index()) != 1 {
			g.fail(l, "assigning to %s", l.Sel.Name)
		}
		if _, isPtr := g.typeOf(l.X).Underlying().(*types.Pointer); isPtr && !g.isAlias(l.X, en) {
			g.fail(l, "pointers")
		}
		x := g.expr(l.X, en)
		g.assignTo(l.X, "["+x+" EXCEPT !."+tlaName(l.Sel.Name)+" = "+value+"]", en, emit)
	default:
		g.fail(l, "assigning to %T", l)
	}
}

// checkShared refuses a change to what a map or slice holds when the change
// is made through a local variable that may share it with another variable:
// TLA+ values are copies, so the other variable would miss the change.
func (g *gen) checkShared(target ast.Expr, en *env) {
	x := target
	for {
		switch e := x.(type) {
		case *ast.ParenExpr:
			x = e.X
			continue
		case *ast.IndexExpr:
			x = e.X
			continue
		case *ast.SelectorExpr:
			x = e.X
			continue
		}
		break
	}
	id, ok := x.(*ast.Ident)
	if !ok || en.isGlobal(id) {
		return
	}
	if a, ok := en.lookupAlias(id.Name); ok {
		g.checkShared(a.expr, a.env)
		return
	}
	if obj := g.m.Info.ObjectOf(id); !g.ownsWhatItHolds(obj) {
		g.fail(target, "a change to a map or slice through %s, which may share it with another variable", id.Name)
	}
}

// ownsWhatItHolds reports whether a local variable only ever gets maps and slices that
// nothing else has.
func (g *gen) ownsWhatItHolds(obj types.Object) bool {
	declared, fresh := false, true
	check := func(x ast.Expr) {
		switch x := ast.Unparen(x).(type) {
		case *ast.CompositeLit:
			return
		case *ast.Ident:
			if g.m.Info.Types[x].IsNil() {
				return
			}
		case *ast.CallExpr:
			id, ok := ast.Unparen(x.Fun).(*ast.Ident)
			if !ok {
				break
			}
			if b, ok := g.m.Info.Uses[id].(*types.Builtin); ok && b.Name() == "make" {
				return
			} else if ok && b.Name() == "append" {
				switch to := ast.Unparen(x.Args[0]).(type) {
				case *ast.CompositeLit:
					return
				case *ast.Ident:
					if g.m.Info.ObjectOf(to) == obj {
						return
					}
				case *ast.CallExpr: // append([]int(nil), xs...)
					if g.m.Info.Types[to.Fun].IsType() && g.m.Info.Types[ast.Unparen(to.Args[0])].IsNil() {
						return
					}
				}
			}
		}
		fresh = false
	}
	for _, n := range g.m.Nodes {
		switch n := n.(type) {
		case *ast.ValueSpec:
			for i, id := range n.Names {
				if g.m.Info.Defs[id] != obj {
					continue
				}
				declared = true
				if len(n.Values) == len(n.Names) {
					check(n.Values[i])
				} else if len(n.Values) > 0 {
					fresh = false
				}
			}
		case *ast.AssignStmt:
			for i, l := range n.Lhs {
				id, ok := ast.Unparen(l).(*ast.Ident)
				if !ok || g.m.Info.ObjectOf(id) != obj {
					continue
				}
				declared = declared || n.Tok == token.DEFINE
				if len(n.Lhs) == len(n.Rhs) {
					check(n.Rhs[i])
				} else {
					fresh = false
				}
			}
		}
	}
	return declared && fresh // a parameter or a range variable is not declared here
}

func (g *gen) isPanic(call *ast.CallExpr) bool {
	if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
		if b, ok := g.m.Info.Uses[id].(*types.Builtin); ok && b.Name() == "panic" {
			return true
		}
	}
	return false
}

// isAlias reports whether e names a pointer receiver of an inlined method.
func (g *gen) isAlias(e ast.Expr, en *env) bool {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return false
	}
	_, ok = en.lookupAlias(id.Name)
	return ok
}
