package tlagen

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"
)

// loopExit is how a loop that contains return statements hands over: if
// cond holds after the loop, the enclosing function returns vals.
type loopExit struct {
	cond string
	vals []string
}

// loop translates a for or range loop into a recursive operator over the
// variables the loop changes: LET RECURSIVE L(...) == ... IN LET t == L(...).
// t is <<returned, result, v1, ..., vn>>. Afterwards the changed variables
// are bound to t's fields.
func (g *gen) loop(s ast.Stmt, en *env, k *kont) (string, *loopExit) {
	var body *ast.BlockStmt
	var pre strings.Builder
	loopEnv := en.child()
	var initNames []string
	switch s := s.(type) {
	case *ast.ForStmt:
		body = s.Body
		if s.Init != nil {
			pre.WriteString(g.applyAssignments(s.Init, loopEnv, k))
			initNames = definedNames(g, s.Init)
		}
	case *ast.RangeStmt:
		body = s.Body
	}
	locals, globals := g.assignedOutside(s, body, en)
	locals = append(locals, initNames...)

	name := g.newName("Loop")
	var params, initArgs []string
	for _, l := range locals {
		params = append(params, g.newName("s"))
		v, _ := loopEnv.lookup(l)
		initArgs = append(initArgs, v)
	}
	for _, idx := range globals {
		params = append(params, g.newName("s"))
		initArgs = append(initArgs, en.ps.globals[idx])
	}
	if !k.globals && len(globals) > 0 {
		g.fail(s, "a function that computes a value may only assign local variables")
	}

	// The body sees the operator's parameters in place of the variables.
	base := fork(loopEnv)
	for i, l := range locals {
		base.set(l, params[i])
	}
	for j, idx := range globals {
		base.ps.globals[idx] = params[len(locals)+j]
	}
	values := func(e *env) string {
		var out []string
		for _, l := range locals {
			v, _ := e.lookup(l)
			out = append(out, v)
		}
		for _, idx := range globals {
			out = append(out, e.ps.globals[idx])
		}
		return strings.Join(out, ", ")
	}
	tuple := func(flag, result string, e *env) string {
		v := values(e)
		if v == "" {
			return "<<" + flag + ", " + result + ">>"
		}
		return "<<" + flag + ", " + result + ", " + v + ">>"
	}
	call := func(args ...string) string {
		all := append([]string{}, args...)
		if v := values0(params); v != "" {
			all = append(all, v)
		}
		return name + "(" + strings.Join(all, ", ") + ")"
	}
	_ = call

	var iterParam, iterInit, header, keyExpr, valExpr, nextIter string
	bodyEnv := base.child()
	switch s := s.(type) {
	case *ast.ForStmt:
		if len(params) == 0 {
			g.fail(s, "a loop that changes no variable")
		}
		cond := "TRUE"
		if s.Cond != nil {
			cond = g.expr(s.Cond, base)
		}
		header = "IF " + cond + " THEN\n"
		_ = cond
	case *ast.RangeStmt:
		x := g.newName("X")
		fmt.Fprintf(&pre, "LET %s == %s IN\n", x, g.expr(s.X, en))
		iterParam = g.newName("ix")
		switch u := g.typeOf(s.X).Underlying().(type) {
		case *types.Slice, *types.Array:
			iterInit = "1"
			header = fmt.Sprintf("IF %s <= Len(%s) THEN\n", iterParam, x)
			keyExpr, valExpr = "("+iterParam+" - 1)", x+"["+iterParam+"]"
			nextIter = iterParam + " + 1"
		case *types.Basic:
			if u.Info()&types.IsInteger == 0 {
				g.fail(s, "ranging over a string")
			}
			iterInit = "0"
			header = fmt.Sprintf("IF %s < %s THEN\n", iterParam, x)
			keyExpr = iterParam
			nextIter = iterParam + " + 1"
		case *types.Map:
			iterInit = "DOMAIN " + x
			kk := g.newName("k")
			pick := fmt.Sprintf("CHOOSE %s \\in %s : TRUE", kk, iterParam)
			if b, ok := u.Key().Underlying().(*types.Basic); ok && b.Info()&types.IsInteger != 0 {
				pick = fmt.Sprintf("CHOOSE %s \\in %s : \\A y_ \\in %s : %s <= y_", kk, iterParam, iterParam, kk)
			}
			key := g.newName("key")
			header = fmt.Sprintf("IF %s # {} THEN\nLET %s == %s IN\n", iterParam, key, pick)
			keyExpr, valExpr = key, x+"["+key+"]"
			nextIter = iterParam + " \\ {" + key + "}"
		default:
			g.fail(s, "ranging over %s", g.typeOf(s.X))
		}
		bindVar := func(e ast.Expr, v string) {
			if e == nil || v == "" {
				return
			}
			id, ok := e.(*ast.Ident)
			if !ok {
				g.fail(e, "a range variable that is not a plain name")
			}
			if id.Name == "_" {
				return
			}
			if s.Tok == token.DEFINE {
				bodyEnv.define(id.Name, v)
			} else if bodyEnv.isGlobal(id) {
				obj := g.m.Info.ObjectOf(id).(*types.Var)
				bodyEnv.ps.globals[g.m.VarIndex[obj]] = v
			} else {
				bodyEnv.set(id.Name, v)
			}
		}
		bindVar(s.Key, keyExpr)
		bindVar(s.Value, valExpr)
	}

	recurse := func(e *env) string {
		args := []string{}
		if iterParam != "" {
			args = append(args, nextIter)
		}
		if v := values(e); v != "" {
			args = append(args, v)
		}
		return name + "(" + strings.Join(args, ", ") + ")"
	}
	bodyK := &kont{node: k.node, globals: k.globals}
	if f, ok := s.(*ast.ForStmt); ok && f.Post != nil {
		bodyK.end = func(e *env) string {
			return g.applyAssignments(f.Post, e, bodyK) + recurse(e)
		}
	} else {
		bodyK.end = recurse
	}
	bodyK.cont = bodyK.end
	bodyK.brk = func(e *env) string { return tuple("0", "0", e) }
	bodyK.ret = func(e *env, vals []string) string {
		switch len(vals) {
		case 0:
			return tuple("1", "0", e)
		case 1:
			return tuple("1", vals[0], e)
		}
		return tuple("1", "<<"+strings.Join(vals, ", ")+">>", e)
	}
	bodyText := g.translate([]frame{{stmts: body.List, env: bodyEnv}}, bodyK)

	allParams := params
	if iterParam != "" {
		allParams = append([]string{iterParam}, params...)
	}
	underscores := make([]string, len(allParams))
	for i := range underscores {
		underscores[i] = "_"
	}
	head := name
	if len(allParams) > 0 {
		head += "(" + strings.Join(allParams, ", ") + ")"
	}
	done := "<<0, 0" + prefixComma(strings.Join(params, ", ")) + ">>"
	args := initArgs
	if iterParam != "" {
		args = append([]string{iterInit}, initArgs...)
	}
	t := g.newName("t")
	fmt.Fprintf(&pre, "LET RECURSIVE %s(%s)\n    %s ==\n      %s      %s\n      ELSE %s\nIN LET %s == %s(%s) IN\n",
		name, strings.Join(underscores, ", "), head, indentBy(header, "      "), indentBy(bodyText, "        "), done,
		t, name, strings.Join(args, ", "))

	// The variables the loop changed.
	for i, l := range locals {
		if i >= len(locals)-len(initNames) {
			break // the loop's own variables end with it
		}
		v := g.newName("v")
		fmt.Fprintf(&pre, "LET %s == %s[%d] IN\n", v, t, i+3)
		en.set(l, v)
	}
	for j, idx := range globals {
		v := g.newName("v")
		fmt.Fprintf(&pre, "LET %s == %s[%d] IN\n", v, t, len(locals)+j+3)
		en.ps.globals[idx] = v
	}

	if !containsReturn(body) {
		return pre.String(), nil
	}
	exit := &loopExit{cond: t + "[1] = 1"}
	if fn, ok := k.node.(*ast.FuncDecl); ok {
		n := g.m.Info.Defs[fn.Name].Type().(*types.Signature).Results().Len()
		switch {
		case n == 1:
			exit.vals = []string{t + "[2]"}
		case n > 1:
			for i := 0; i < n; i++ {
				exit.vals = append(exit.vals, fmt.Sprintf("%s[2][%d]", t, i+1))
			}
		}
	}
	return pre.String(), exit
}

func values0(params []string) string { return strings.Join(params, ", ") }

func prefixComma(s string) string {
	if s == "" {
		return ""
	}
	return ", " + s
}

func containsReturn(n ast.Node) bool {
	found := false
	ast.Inspect(n, func(x ast.Node) bool {
		switch x.(type) {
		case *ast.ReturnStmt:
			found = true
		case *ast.FuncLit:
			return false
		}
		return !found
	})
	return found
}

// assignedOutside lists the variables declared outside a loop that its
// body assigns: locals by name, package variables by index.
func (g *gen) assignedOutside(loop ast.Stmt, body *ast.BlockStmt, en *env) ([]string, []int) {
	var locals []string
	var globals []int
	seenL := map[string]bool{}
	seenG := map[int]bool{}
	add := func(target ast.Expr) {
		for {
			switch t := target.(type) {
			case *ast.ParenExpr:
				target = t.X
				continue
			case *ast.IndexExpr:
				target = t.X
				continue
			case *ast.SelectorExpr:
				target = t.X
				continue
			case *ast.StarExpr:
				g.fail(t, "pointers")
			}
			break
		}
		id, ok := target.(*ast.Ident)
		if !ok || id.Name == "_" {
			return
		}
		if _, isAlias := en.lookupAlias(id.Name); isAlias {
			g.fail(id, "changing a method's receiver, or a map or slice argument, inside a loop")
		}
		obj, ok := g.m.Info.ObjectOf(id).(*types.Var)
		if !ok {
			return
		}
		if idx, ok := g.m.VarIndex[obj]; ok {
			if !seenG[idx] {
				seenG[idx] = true
				globals = append(globals, idx)
			}
			return
		}
		if obj.Pos() >= loop.Pos() && obj.Pos() < loop.End() {
			return // declared inside the loop
		}
		if !seenL[id.Name] {
			seenL[id.Name] = true
			locals = append(locals, id.Name)
		}
	}
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.AssignStmt:
			for _, l := range s.Lhs {
				if id, ok := l.(*ast.Ident); ok && s.Tok == token.DEFINE && g.m.Info.Defs[id] != nil {
					continue
				}
				add(l)
			}
		case *ast.IncDecStmt:
			add(s.X)
		case *ast.RangeStmt:
			if s.Tok == token.ASSIGN {
				if s.Key != nil {
					add(s.Key)
				}
				if s.Value != nil {
					add(s.Value)
				}
			}
		case *ast.FuncLit:
			return false
		}
		return true
	}
	ast.Inspect(body, visit)
	if r, ok := loop.(*ast.RangeStmt); ok && r.Tok == token.ASSIGN {
		if r.Key != nil {
			add(r.Key)
		}
		if r.Value != nil {
			add(r.Value)
		}
	}
	if f, ok := loop.(*ast.ForStmt); ok && f.Post != nil {
		ast.Inspect(f.Post, visit)
	}
	return locals, globals
}
