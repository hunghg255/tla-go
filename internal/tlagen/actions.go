package tlagen

import (
	"fmt"
	"go/ast"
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
	ps := &pathState{globals: append([]string{}, frames[0].env.ps.globals...)}
	memo := map[*env]*env{}
	out := make([]frame, len(frames))
	for i, f := range frames {
		out[i] = frame{stmts: f.stmts, i: f.i, env: f.env.cloneChain(ps, memo), boundary: f.boundary}
	}
	return out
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

	// Start: bind the parameters, run the body.
	root := newEnv(g, false)
	for i, p := range a.Params {
		root.define(p.Name, fmt.Sprintf("args[%d]", i+1))
	}
	body := g.translate([]frame{{stmts: a.Decl.Body.List, env: root}}, ctx)
	start = fmt.Sprintf("%s_Start(args) ==\n  /\\ %s\n  /\\ vars' # vars\n\n", name, indentBy(body, "     "))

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
		cont := g.translate(frames, ctx)
		branches = append(branches, fmt.Sprintf("(/\\ tasks[ti].pc = %s\n             /\\ %s%s)", tlaString(g.pauseID(next)),
			indentBy(bind.String(), "                "), indentBy(cont, "                ")))
	}
	if len(branches) == 0 {
		resumes = fmt.Sprintf("%s_Resume(args) == FALSE\n\n", name)
	} else {
		resumes = fmt.Sprintf("%s_Resume(args) ==\n  /\\ \\E ti \\in 1..Len(tasks) :\n     /\\ tasks[ti].act = %s\n     /\\ tasks[ti].args = args\n     /\\ \\/ %s\n  /\\ vars' # vars\n\n",
			name, tlaString(a.Name), strings.Join(branches, "\n        \\/ "))
	}
	return
}

func indentBy(s, pad string) string { return strings.ReplaceAll(s, "\n", "\n"+pad) }

type localBinding struct{ name, tla string }

// resumeFrames rebuilds the blocks around a pause point: the statements
// still to run in each enclosing block, and the locals in scope, which
// are read back from the task's record.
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
		frames = append(frames, frame{stmts: step.stmts, i: next, env: cur})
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

// mutexOf returns the package variable index of a mu.Lock()/mu.Unlock()
// call's mutex, and the method name.
func (g *gen) mutexCall(call *ast.CallExpr) (int, string, bool) {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return 0, "", false
	}
	s := g.m.Info.Selections[sel]
	if s == nil || s.Kind() != types.MethodVal {
		return 0, "", false
	}
	recv := s.Recv()
	if p, ok := recv.(*types.Pointer); ok {
		recv = p.Elem()
	}
	if !model.IsMutex(recv) {
		return 0, "", false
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

// translate turns the remaining statements of a path into a TLA+ formula
// that sets the next state, forking at every if.
func (g *gen) translate(frames []frame, ctx *actionCtx) string {
	for {
		if len(frames) == 0 {
			return g.end(nil, ctx, nil)
		}
		top := &frames[len(frames)-1]
		if top.i >= len(top.stmts) {
			last := frames[len(frames)-1]
			frames = frames[:len(frames)-1]
			if len(frames) == 0 {
				return g.end(last.env, ctx, nil)
			}
			continue
		}
		s := top.stmts[top.i]
		top.i++
		en := top.env
		switch s := s.(type) {
		case *ast.EmptyStmt:
		case *ast.AssignStmt, *ast.IncDecStmt, *ast.DeclStmt:
			var lets strings.Builder
			// Evaluate every right-hand side before assigning any.
			type pending struct {
				target ast.Expr
				name   string
			}
			var todo []pending
			g.assignments(s, en, func(target ast.Expr, value string) {
				name := g.newName("v")
				fmt.Fprintf(&lets, "LET %s == %s IN\n", name, value)
				todo = append(todo, pending{target, name})
			})
			for _, p := range todo {
				switch t := p.target.(type) {
				case *defineTarget:
					en.define(t.Name, p.name)
				case *ast.Ident:
					if en.isGlobal(t) {
						v := g.m.Info.ObjectOf(t).(*types.Var)
						en.ps.globals[g.m.VarIndex[v]] = p.name
					} else {
						en.set(t.Name, p.name)
					}
				}
			}
			return lets.String() + g.translate(frames, ctx)
		case *ast.ReturnStmt:
			if len(s.Results) > 0 {
				g.fail(s, "returning a value from an inlined call")
			}
			for len(frames) > 0 {
				f := frames[len(frames)-1]
				frames = frames[:len(frames)-1]
				if f.boundary {
					break
				}
				if len(frames) == 0 {
					return g.end(f.env, ctx, nil)
				}
			}
		case *ast.BlockStmt:
			frames = append(frames, frame{stmts: s.List, env: en.child()})
		case *ast.IfStmt:
			inner := en.child()
			var pre string
			if s.Init != nil {
				frames2 := append(frames, frame{stmts: []ast.Stmt{s.Init, &ast.IfStmt{If: s.If, Cond: s.Cond, Body: s.Body, Else: s.Else}}, env: inner})
				return g.translate(frames2, ctx)
			}
			cond := g.expr(s.Cond, en)
			thenFrames := cloneFrames(frames)
			thenFrames = append(thenFrames, frame{stmts: s.Body.List, env: thenFrames[len(thenFrames)-1].env.child()})
			thenPart := g.translate(thenFrames, ctx)
			elseFrames := cloneFrames(frames)
			switch el := s.Else.(type) {
			case *ast.BlockStmt:
				elseFrames = append(elseFrames, frame{stmts: el.List, env: elseFrames[len(elseFrames)-1].env.child()})
			case *ast.IfStmt:
				elseFrames = append(elseFrames, frame{stmts: []ast.Stmt{el}, env: elseFrames[len(elseFrames)-1].env.child()})
			}
			elsePart := g.translate(elseFrames, ctx)
			_ = pre
			return "IF " + cond + "\nTHEN " + indentBy(thenPart, "     ") + "\nELSE " + indentBy(elsePart, "     ")
		case *ast.SwitchStmt:
			frames = append(frames, frame{stmts: []ast.Stmt{switchToIf(s)}, env: en})
		case *ast.ExprStmt:
			call, ok := ast.Unparen(s.X).(*ast.CallExpr)
			if !ok {
				g.fail(s, "this expression statement")
			}
			if g.m.IsTlaCall(call, "Yield") {
				return g.pause(frames, s, ctx)
			}
			if g.m.IsTlaCall(call, "Assume") {
				cond := g.expr(call.Args[0], en)
				return "IF " + cond + "\nTHEN " + indentBy(g.translate(frames, ctx), "     ") + "\nELSE FALSE"
			}
			if g.isPanic(call) {
				return "FALSE"
			}
			if idx, method, ok := g.mutexCall(call); ok {
				held := en.ps.globals[idx]
				switch method {
				case "Lock":
					locked := cloneFrames(frames)
					locked[0].env.ps.globals[idx] = "TRUE"
					waiting := cloneFrames(frames)
					waiting[len(waiting)-1].i-- // run the Lock again when resumed
					return "IF ~" + held + "\nTHEN " + indentBy(g.translate(locked, ctx), "     ") +
						"\nELSE " + indentBy(g.pause(waiting, s, ctx), "     ")
				case "Unlock":
					en.ps.globals[idx] = "FALSE"
					return "IF " + held + "\nTHEN " + indentBy(g.translate(frames, ctx), "     ") +
						"\nELSE Assert(FALSE, \"fatal error: sync: unlock of unlocked mutex\")"
				}
				g.fail(s, "the mutex method %s", method)
			}
			if g.isPrint(call) {
				continue
			}
			if decl := g.userFunc(call); decl != nil {
				frames = append(frames, g.inline(call, decl, en))
				continue
			}
			g.fail(s, "this call as a statement")
		case *ast.ForStmt, *ast.RangeStmt:
			g.fail(s, "loops (the native engine checks them: drop --engine tlc)")
		case *ast.DeferStmt:
			g.fail(s, "defer (the native engine checks it: drop --engine tlc)")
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

func (g *gen) userFunc(call *ast.CallExpr) *ast.FuncDecl {
	id, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return nil
	}
	f, ok := g.m.Info.Uses[id].(*types.Func)
	if !ok {
		return nil
	}
	return g.m.Funcs[f]
}

// inline starts the body of a called function as a new frame.
func (g *gen) inline(call *ast.CallExpr, decl *ast.FuncDecl, en *env) frame {
	sig := g.m.Info.Defs[decl.Name].Type().(*types.Signature)
	if sig.Variadic() {
		g.fail(call, "variadic functions")
	}
	callee := &env{g: g, locals: map[string]string{}, ps: en.ps}
	var lets []ast.Stmt
	_ = lets
	for i, a := range call.Args {
		callee.define(sig.Params().At(i).Name(), "("+g.expr(a, en)+")")
	}
	return frame{stmts: decl.Body.List, env: callee, boundary: true}
}

// pause ends a path at a tla.Yield or a mutex the call waits for.
func (g *gen) pause(frames []frame, at ast.Stmt, ctx *actionCtx) string {
	for _, f := range frames {
		if f.boundary {
			g.fail(at, "pausing inside a called function; call tla.Yield in the action itself")
		}
	}
	ctx.pauses[at] = true
	inner := frames[len(frames)-1].env
	return g.end(inner, ctx, at)
}

// end writes the next state of a path: the package variables, and the task
// list, where the call is either finished or paused at a statement.
func (g *gen) end(en *env, ctx *actionCtx, pausedAt ast.Stmt) string {
	var globals []string
	if en != nil {
		globals = en.ps.globals
	} else {
		globals = g.globals
	}
	var b strings.Builder
	b.WriteString("(")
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
