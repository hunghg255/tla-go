package tlagen

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
	"strings"

	"github.com/hunghg255/tla-go/internal/model"
)

// frame is one block being translated: its statements, the next one, and
// the scope of its locals.
type frame struct {
	stmts    []ast.Stmt
	i        int
	env      *env
	boundary bool // the body of an inlined call: return stops here
	top      bool // the action's own body, where defer is allowed
}

// kont says how the paths of a translation end.
type kont struct {
	node    ast.Node
	end     func(en *env) string                // the statements ran out
	ret     func(en *env, vals []string) string // a return statement
	brk     func(en *env) string                // break, inside a loop
	cont    func(en *env) string                // continue, inside a loop
	pause   func(frames []frame, at ast.Stmt) string
	globals bool // may change package variables
	inline  bool // may inline calls of functions with effects
}

type actionCtx struct {
	ai     int
	a      *model.Action
	resume bool // translating a resume: the task is tasks[ti]
	pauses map[ast.Stmt]bool
}

// pauseID names a pause point in the generated module.
func (g *gen) pauseID(s ast.Stmt) string { return "p" + strconv.Itoa(g.m.NodeIDs[s]) }

func cloneFrames(frames []frame) []frame {
	old := frames[0].env.ps
	ps := &pathState{globals: append([]string{}, old.globals...), defers: append([]int{}, old.defers...)}
	memo := map[*env]*env{}
	out := make([]frame, len(frames))
	for i, f := range frames {
		out[i] = f
		out[i].env = f.env.cloneChain(ps, memo)
	}
	return out
}

// fork copies an environment chain for one branch of an if.
func fork(en *env) *env {
	ps := &pathState{globals: append([]string{}, en.ps.globals...), defers: append([]int{}, en.ps.defers...)}
	return en.cloneChain(ps, map[*env]*env{})
}

func (g *gen) actionKont(ctx *actionCtx) *kont {
	k := &kont{globals: true, inline: true, node: ctx.a.Decl}
	k.end = func(en *env) string { return g.end(en, ctx, nil) }
	k.ret = func(en *env, vals []string) string { return g.end(en, ctx, nil) }
	k.pause = func(frames []frame, at ast.Stmt) string {
		for _, f := range frames {
			if f.boundary {
				g.fail(at, "pausing inside a called function; call tla.Yield in the action itself")
			}
		}
		ctx.pauses[at] = true
		return g.end(frames[len(frames)-1].env, ctx, at)
	}
	return k
}

// valueKont is for a function that computes a value: a rule or a helper.
func (g *gen) valueKont(fn *ast.FuncDecl) *kont {
	return &kont{
		node: fn,
		end: func(*env) string {
			g.fail(fn, "%s can end without returning a value", fn.Name.Name)
			return ""
		},
		ret: func(en *env, vals []string) string {
			if len(vals) == 1 {
				return vals[0]
			}
			return "<<" + strings.Join(vals, ", ") + ">>"
		},
	}
}

// rule translates a function that takes nothing and returns a bool. With
// step set, it is a rule about a step: variables mean their value after the
// step, and tla.Old(e) their value before it.
func (g *gen) rule(decl *ast.FuncDecl, step bool) string {
	en := newEnv(g, step)
	return g.translate([]frame{{stmts: decl.Body.List, env: en}}, g.valueKont(decl))
}

// action translates one action into its Start and Resume operators.
func (g *gen) action(ai int, a *model.Action) (start, resumes, argSet string, params []string) {
	name := tlaName(a.Name)
	combos, err := g.in.ArgCombos(a)
	if err != nil {
		g.fail(a.Decl, "%v", err)
	}
	sets := make([]string, len(combos))
	for i, c := range combos {
		sets[i] = g.seq(a.Decl, c)
	}
	argSet = "{" + strings.Join(sets, ", ") + "}"
	for _, p := range a.Params {
		params = append(params, p.Name)
	}
	ctx := &actionCtx{ai: ai, a: a, pauses: map[ast.Stmt]bool{}}
	k := g.actionKont(ctx)

	// Start: bind the parameters, run the body.
	root := newEnv(g, false)
	for i, p := range a.Params {
		root.define(p.Name, fmt.Sprintf("args[%d]", i+1))
	}
	body := g.translate([]frame{{stmts: a.Decl.Body.List, env: root, top: true}}, k)
	guard, count, keep := "", "", ""
	if a.MaxCalls > 0 {
		guard = fmt.Sprintf("  /\\ calls.%s < %d\n", name, a.MaxCalls)
		count = fmt.Sprintf("  /\\ calls' = IF core' = core THEN calls ELSE [calls EXCEPT !.%s = @ + 1]\n", name)
	} else if g.hasMaxCalls() {
		count = "  /\\ UNCHANGED calls\n"
	}
	if g.hasMaxCalls() {
		keep = "  /\\ UNCHANGED calls\n"
	}
	start = fmt.Sprintf("%s_Start(args) ==\n%s  /\\ %s\n%s  /\\ vars' # vars\n\n", name, guard, indentBy(body, "     "), count)

	// Resume: one branch per pause point found while translating.
	ctx.resume = true
	var branches []string
	done := map[ast.Stmt]bool{}
	for {
		var next ast.Stmt
		for p := range ctx.pauses {
			if !done[p] && (next == nil || g.m.NodeIDs[p] < g.m.NodeIDs[next]) {
				next = p
			}
		}
		if next == nil {
			break
		}
		done[next] = true
		frames, locals := g.resumeFrames(a, next)
		var bind strings.Builder
		for _, l := range locals {
			fmt.Fprintf(&bind, "LET %s == tasks[ti].locals[%s] IN\n", l.tla, tlaString(l.name))
		}
		cont := g.translate(frames, k)
		branches = append(branches, fmt.Sprintf("(/\\ tasks[ti].pc = %s\n             /\\ %s%s)", tlaString(g.pauseID(next)),
			indentBy(bind.String(), "                "), indentBy(cont, "                ")))
	}
	if len(branches) == 0 {
		resumes = fmt.Sprintf("%s_Resume(args) == FALSE\n\n", name)
	} else {
		resumes = fmt.Sprintf("%s_Resume(args) ==\n  /\\ \\E ti \\in 1..Len(tasks) :\n     /\\ tasks[ti].act = %s\n     /\\ tasks[ti].args = args\n     /\\ \\/ %s\n%s  /\\ vars' # vars\n\n",
			name, tlaString(a.Name), strings.Join(branches, "\n        \\/ "), keep)
	}
	return
}

func indentBy(s, pad string) string { return strings.ReplaceAll(s, "\n", "\n"+pad) }

type localBinding struct{ name, tla string }

// resumeFrames rebuilds the blocks around a pause point: the statements
// still to run in each enclosing block, the locals in scope (read back from
// the task's record) and the deferred unlocks.
func (g *gen) resumeFrames(a *model.Action, p ast.Stmt) ([]frame, []localBinding) {
	path := g.pathTo(a.Decl.Body.List, p)
	if path == nil {
		g.fail(p, "a pause inside a loop or a switch")
	}
	root := newEnv(g, false)
	var frames []frame
	var locals []localBinding
	cur := root
	bind := func(e *env, name string) {
		t := g.newName("r")
		e.define(name, t)
		locals = append(locals, localBinding{name, t})
	}
	for _, prm := range a.Params {
		bind(root, prm.Name)
	}
	for _, s := range path[0].stmts[:path[0].i] {
		if d, ok := s.(*ast.DeferStmt); ok {
			idx, _, _ := g.mutexCall(d.Call)
			root.ps.defers = append(root.ps.defers, idx)
		}
	}
	for depth, step := range path {
		if depth > 0 {
			cur = cur.child()
		}
		for _, init := range step.inits {
			for _, n := range definedNames(g, init) {
				bind(cur, n)
			}
		}
		for _, s := range step.stmts[:step.i] {
			for _, n := range definedNames(g, s) {
				bind(cur, n)
			}
		}
		next := step.i + 1
		if depth == len(path)-1 && !g.isYield(p) {
			next = step.i // a mutex Lock runs again
		}
		frames = append(frames, frame{stmts: step.stmts, i: next, env: cur, top: depth == 0})
	}
	return frames, locals
}

type pathStep struct {
	stmts []ast.Stmt
	i     int        // the statement on the path
	inits []ast.Stmt // if-init statements whose scope this block is in
}

// pathTo finds p in nested blocks and ifs; nil if it is elsewhere.
func (g *gen) pathTo(stmts []ast.Stmt, p ast.Stmt) []pathStep {
	for i, s := range stmts {
		if s == p {
			return []pathStep{{stmts: stmts, i: i}}
		}
		switch s := s.(type) {
		case *ast.BlockStmt:
			if rest := g.pathTo(s.List, p); rest != nil {
				return append([]pathStep{{stmts: stmts, i: i}}, rest...)
			}
		case *ast.IfStmt:
			var inits []ast.Stmt
			for cur := s; cur != nil; {
				if cur.Init != nil {
					inits = append(inits, cur.Init)
				}
				if rest := g.pathTo(cur.Body.List, p); rest != nil {
					rest[0].inits = append(inits, rest[0].inits...)
					return append([]pathStep{{stmts: stmts, i: i}}, rest...)
				}
				switch el := cur.Else.(type) {
				case *ast.BlockStmt:
					if rest := g.pathTo(el.List, p); rest != nil {
						rest[0].inits = append(inits, rest[0].inits...)
						return append([]pathStep{{stmts: stmts, i: i}}, rest...)
					}
					cur = nil
				case *ast.IfStmt:
					cur = el
				default:
					cur = nil
				}
			}
		}
	}
	return nil
}

func definedNames(g *gen, s ast.Stmt) []string {
	var out []string
	switch s := s.(type) {
	case *ast.AssignStmt:
		for _, l := range s.Lhs {
			if id, ok := l.(*ast.Ident); ok && id.Name != "_" && g.m.Info.Defs[id] != nil {
				out = append(out, id.Name)
			}
		}
	case *ast.DeclStmt:
		if gd, ok := s.Decl.(*ast.GenDecl); ok {
			for _, spec := range gd.Specs {
				if vs, ok := spec.(*ast.ValueSpec); ok {
					for _, n := range vs.Names {
						if n.Name != "_" {
							if _, isVar := g.m.Info.Defs[n].(*types.Var); isVar {
								out = append(out, n.Name)
							}
						}
					}
				}
			}
		}
	}
	return out
}

func (g *gen) isYield(s ast.Stmt) bool {
	es, ok := s.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := es.X.(*ast.CallExpr)
	return ok && g.m.IsTlaCall(call, "Yield")
}

// mutexCall returns the package variable index of a mu.Lock()/mu.Unlock()
// call's mutex, and the method name.
func (g *gen) mutexCall(call *ast.CallExpr) (int, string, bool) {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return 0, "", false
	}
	s := g.m.Selections[sel]
	if s == nil || s.Kind() != types.MethodVal {
		return 0, "", false
	}
	recv := s.Obj().Type().(*types.Signature).Recv().Type()
	if p, ok := recv.(*types.Pointer); ok {
		recv = p.Elem()
	}
	if !model.IsMutex(recv) {
		return 0, "", false
	}
	if len(s.Index()) > 1 {
		g.fail(call, "a mutex that is not a package variable")
	}
	id, ok := ast.Unparen(sel.X).(*ast.Ident)
	if !ok {
		g.fail(call, "a mutex that is not a package variable")
	}
	v, _ := g.m.Info.ObjectOf(id).(*types.Var)
	idx, ok := g.m.VarIndex[v]
	if !ok {
		g.fail(call, "a mutex that is not a package variable")
	}
	return idx, s.Obj().Name(), true
}

// applyAssignments translates an assignment statement into LETs and
// records the new values in the environments.
func (g *gen) applyAssignments(s ast.Stmt, en *env, k *kont) string {
	var lets strings.Builder
	type pending struct {
		target ast.Expr
		env    *env
		name   string
	}
	var todo []pending
	// Evaluate every right-hand side before assigning any.
	g.assignments(s, en, func(target ast.Expr, tenv *env, value string) {
		name := g.newName("v")
		fmt.Fprintf(&lets, "LET %s == %s IN\n", name, value)
		todo = append(todo, pending{target, tenv, name})
	})
	for _, p := range todo {
		switch t := p.target.(type) {
		case *defineTarget:
			p.env.define(t.Name, p.name)
		case *ast.Ident:
			if p.env.isGlobal(t) {
				if !k.globals {
					g.fail(s, "a function that computes a value may only assign local variables")
				}
				v := g.m.Info.ObjectOf(t).(*types.Var)
				p.env.ps.globals[g.m.VarIndex[v]] = p.name
			} else {
				p.env.set(t.Name, p.name)
			}
		}
	}
	return lets.String()
}

// translate turns the remaining statements of a path into TLA+, forking
// at every if. How a path ends is up to k.
func (g *gen) translate(frames []frame, k *kont) string {
	var last *env
	for {
		if len(frames) == 0 {
			return k.end(last)
		}
		top := &frames[len(frames)-1]
		if top.i >= len(top.stmts) {
			last = top.env
			if top.boundary { // an inlined call returns into its caller
				frames = frames[:len(frames)-1]
				if len(frames) > 0 {
					last = frames[len(frames)-1].env
				}
				continue
			}
			frames = frames[:len(frames)-1]
			continue
		}
		s := top.stmts[top.i]
		top.i++
		en := top.env
		switch s := s.(type) {
		case *ast.EmptyStmt:
		case *ast.AssignStmt, *ast.IncDecStmt, *ast.DeclStmt:
			return g.applyAssignments(s, en, k) + g.translate(frames, k)
		case *ast.ReturnStmt:
			inlined := false
			for i := len(frames) - 1; i >= 0; i-- {
				if frames[i].boundary {
					inlined = true
					if len(s.Results) > 0 {
						g.fail(s, "returning a value from an inlined call")
					}
					frames = frames[:i]
					break
				}
			}
			if inlined {
				if len(frames) == 0 {
					return k.end(en)
				}
				continue
			}
			var vals []string
			if len(s.Results) == 1 {
				if tup, ok := g.typeOf(s.Results[0]).(*types.Tuple); ok {
					t := g.expr(s.Results[0], en)
					for i := 0; i < tup.Len(); i++ {
						vals = append(vals, fmt.Sprintf("(%s)[%d]", t, i+1))
					}
				}
			}
			if vals == nil {
				for _, r := range s.Results {
					vals = append(vals, g.expr(r, en))
				}
			}
			return k.ret(en, vals)
		case *ast.BranchStmt:
			switch {
			case s.Label != nil:
				g.fail(s, "labeled break and continue")
			case s.Tok == token.BREAK && k.brk != nil:
				return k.brk(en)
			case s.Tok == token.CONTINUE && k.cont != nil:
				return k.cont(en)
			}
			g.fail(s, "%s here", s.Tok)
		case *ast.BlockStmt:
			frames = append(frames, frame{stmts: s.List, env: en.child()})
		case *ast.IfStmt:
			if s.Init != nil {
				inner := en.child()
				frames = append(frames, frame{stmts: []ast.Stmt{s.Init, &ast.IfStmt{If: s.If, Cond: s.Cond, Body: s.Body, Else: s.Else}}, env: inner})
				continue
			}
			cond := g.expr(s.Cond, en)
			thenFrames := cloneFrames(frames)
			thenFrames = append(thenFrames, frame{stmts: s.Body.List, env: thenFrames[len(thenFrames)-1].env.child()})
			thenPart := g.translate(thenFrames, k)
			elseFrames := cloneFrames(frames)
			switch el := s.Else.(type) {
			case *ast.BlockStmt:
				elseFrames = append(elseFrames, frame{stmts: el.List, env: elseFrames[len(elseFrames)-1].env.child()})
			case *ast.IfStmt:
				elseFrames = append(elseFrames, frame{stmts: []ast.Stmt{el}, env: elseFrames[len(elseFrames)-1].env.child()})
			}
			elsePart := g.translate(elseFrames, k)
			return "IF " + cond + "\nTHEN " + indentBy(thenPart, "     ") + "\nELSE " + indentBy(elsePart, "     ")
		case *ast.SwitchStmt:
			ast.Inspect(s.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.BranchStmt:
					if n.Tok == token.BREAK || n.Tok == token.FALLTHROUGH {
						g.fail(n, "%s inside a switch", n.Tok)
					}
				case *ast.ForStmt, *ast.RangeStmt, *ast.FuncLit:
					return false
				}
				return true
			})
			frames = append(frames, frame{stmts: []ast.Stmt{switchToIf(s)}, env: en})
		case *ast.ForStmt, *ast.RangeStmt:
			pre, after := g.loop(s, en, k)
			if after == nil {
				return pre + g.translate(frames, k)
			}
			return pre + "IF " + after.cond + "\nTHEN " + indentBy(k.ret(en, after.vals), "     ") +
				"\nELSE " + indentBy(g.translate(frames, k), "     ")
		case *ast.DeferStmt:
			idx, method, ok := g.mutexCall(s.Call)
			if !ok || method != "Unlock" || !top.top || k.pause == nil {
				g.fail(s, "defer, except defer mu.Unlock() in an action's own body")
			}
			en.ps.defers = append(en.ps.defers, idx)
		case *ast.ExprStmt:
			call, ok := ast.Unparen(s.X).(*ast.CallExpr)
			if !ok {
				g.fail(s, "this expression statement")
			}
			if g.m.IsTlaCall(call, "Yield") {
				if k.pause == nil {
					g.fail(s, "tla.Yield here (only an action's own statements may pause, not a loop or a helper)")
				}
				return k.pause(frames, s)
			}
			if g.m.IsTlaCall(call, "Assume") {
				cond := g.expr(call.Args[0], en)
				refuse := "FALSE"
				if k.pause == nil {
					refuse = `Assert(FALSE, "tla.Assume refused the call")`
				}
				return "IF " + cond + "\nTHEN " + indentBy(g.translate(frames, k), "     ") + "\nELSE " + refuse
			}
			if g.isPanic(call) {
				if k.pause == nil && !k.globals {
					return `Assert(FALSE, "panic")`
				}
				return "FALSE"
			}
			if idx, method, ok := g.mutexCall(call); ok {
				if !k.globals {
					g.fail(s, "a mutex in a function that computes a value")
				}
				held := en.ps.globals[idx]
				switch method {
				case "Lock":
					if k.pause == nil {
						g.fail(s, "mu.Lock() in a loop")
					}
					locked := cloneFrames(frames)
					locked[0].env.ps.globals[idx] = "TRUE"
					waiting := cloneFrames(frames)
					waiting[len(waiting)-1].i-- // run the Lock again when resumed
					return "IF ~" + held + "\nTHEN " + indentBy(g.translate(locked, k), "     ") +
						"\nELSE " + indentBy(k.pause(waiting, s), "     ")
				case "Unlock":
					en.ps.globals[idx] = "FALSE"
					return "IF " + held + "\nTHEN " + indentBy(g.translate(frames, k), "     ") +
						"\nELSE Assert(FALSE, \"fatal error: sync: unlock of unlocked mutex\")"
				}
				g.fail(s, "the mutex method %s", method)
			}
			if g.isPrint(call) {
				continue
			}
			if decl, recv := g.userFunc(call); decl != nil && k.inline {
				frames = append(frames, g.inline(call, decl, recv, en))
				continue
			}
			g.fail(s, "this call as a statement")
		default:
			g.fail(s, "the statement %T", s)
		}
	}
}

func (g *gen) isPrint(call *ast.CallExpr) bool {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	pkg, ok := g.m.Info.Uses[id].(*types.PkgName)
	return ok && pkg.Imported().Path() == "fmt" && strings.HasPrefix(sel.Sel.Name, "Print")
}

// userFunc finds the declaration a call runs, and its receiver expression
// for a method call.
func (g *gen) userFunc(call *ast.CallExpr) (*ast.FuncDecl, ast.Expr) {
	fun := ast.Unparen(call.Fun)
	switch ix := fun.(type) { // f[int](x)
	case *ast.IndexExpr:
		fun = ix.X
	case *ast.IndexListExpr:
		fun = ix.X
	}
	switch f := fun.(type) {
	case *ast.Ident:
		if fn, ok := g.m.Info.Uses[f].(*types.Func); ok {
			return g.m.FuncDecl(fn, g.m.Info.Instances[f].TypeArgs), nil
		}
	case *ast.SelectorExpr:
		if sel := g.m.Selections[f]; sel != nil && sel.Kind() == types.MethodVal && len(sel.Index()) == 1 {
			if fn, ok := sel.Obj().(*types.Func); ok && g.m.Funcs[fn.Origin()] != nil {
				return g.m.FuncDecl(fn, nil), f.X
			}
		}
	}
	return nil, nil
}

// inline starts the body of a called function as a new frame. A pointer
// receiver becomes an alias of the receiver expression, so assignments
// through it change the caller's variable.
func (g *gen) inline(call *ast.CallExpr, decl *ast.FuncDecl, recv ast.Expr, en *env) frame {
	sig := g.m.Info.Defs[decl.Name].Type().(*types.Signature)
	if sig.Variadic() {
		g.fail(call, "variadic functions")
	}
	callee := &env{g: g, locals: map[string]string{}, ps: en.ps}
	if recv != nil && len(decl.Recv.List[0].Names) > 0 {
		name := decl.Recv.List[0].Names[0].Name
		if _, isPtr := sig.Recv().Type().(*types.Pointer); isPtr {
			if _, recvIsPtr := g.typeOf(recv).Underlying().(*types.Pointer); recvIsPtr {
				g.fail(call, "pointers")
			}
			callee.alias(name, recv, en)
		} else {
			g.pass(callee, decl, sig.Recv(), recv, en)
		}
	}
	for i, a := range call.Args {
		g.pass(callee, decl, sig.Params().At(i), a, en)
	}
	return frame{stmts: decl.Body.List, env: callee, boundary: true}
}

// pass gives a parameter its argument. A map or slice is shared with the
// caller's variable: where the function keeps the parameter as it is, the
// parameter is another name for that variable.
func (g *gen) pass(callee *env, decl *ast.FuncDecl, param *types.Var, arg ast.Expr, en *env) {
	switch g.typeOf(arg).Underlying().(type) {
	case *types.Map, *types.Slice:
		if isVariable(arg) && !g.assigned(decl, param.Name()) {
			callee.alias(param.Name(), arg, en)
			return
		}
	}
	callee.define(param.Name(), "("+g.expr(arg, en)+")")
}

// isVariable reports whether e is x or x.f.
func isVariable(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name != "nil"
	case *ast.ParenExpr:
		return isVariable(e.X)
	case *ast.SelectorExpr:
		return isVariable(e.X)
	}
	return false
}

// assigned reports whether a function assigns to a variable called name.
func (g *gen) assigned(decl *ast.FuncDecl, name string) bool {
	found := false
	is := func(e ast.Expr) {
		if id, ok := ast.Unparen(e).(*ast.Ident); ok && id.Name == name {
			found = true
		}
	}
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			for _, l := range n.Lhs {
				is(l)
			}
		case *ast.RangeStmt:
			if n.Key != nil {
				is(n.Key)
			}
			if n.Value != nil {
				is(n.Value)
			}
		}
		return true
	})
	return found
}

// end writes the next state of a path: the package variables, and the task
// list, where the call is either finished or paused at a statement.
func (g *gen) end(en *env, ctx *actionCtx, pausedAt ast.Stmt) string {
	globals := append([]string{}, g.globals...)
	var asserts []string
	if en != nil {
		globals = append([]string{}, en.ps.globals...)
		if pausedAt == nil {
			for i := len(en.ps.defers) - 1; i >= 0; i-- {
				idx := en.ps.defers[i]
				asserts = append(asserts, fmt.Sprintf("Assert(%s, \"fatal error: sync: unlock of unlocked mutex\")", globals[idx]))
				globals[idx] = "FALSE"
			}
		}
	}
	var b strings.Builder
	b.WriteString("(")
	for _, a := range asserts {
		fmt.Fprintf(&b, "/\\ %s\n ", a)
	}
	for i, name := range g.globals {
		fmt.Fprintf(&b, "/\\ %s' = %s\n ", name, globals[i])
	}
	switch {
	case pausedAt == nil && !ctx.resume:
		b.WriteString("/\\ tasks' = tasks")
	case pausedAt == nil && ctx.resume:
		b.WriteString("/\\ tasks' = RemoveAt(tasks, ti)")
	default:
		names, values := en.live()
		locals := "<<>>"
		if len(names) > 0 {
			parts := make([]string, len(names))
			for i := range names {
				parts[i] = "(" + tlaString(names[i]) + " :> " + values[i] + ")"
			}
			locals = "(" + strings.Join(parts, " @@ ") + ")"
		}
		pc := tlaString(g.pauseID(pausedAt))
		if ctx.resume {
			fmt.Fprintf(&b, "/\\ tasks' = [tasks EXCEPT ![ti] = [@ EXCEPT !.pc = %s, !.locals = %s]]", pc, locals)
		} else {
			fmt.Fprintf(&b, "/\\ Len(tasks) < MaxTasks\n /\\ tasks' = Append(tasks, [id |-> FreeId(tasks), act |-> %s, args |-> args, pc |-> %s, locals |-> %s])",
				tlaString(ctx.a.Name), pc, locals)
		}
	}
	b.WriteString(")")
	return b.String()
}
