package interp

import (
	"go/ast"
	"go/token"
	"go/types"
	"unicode/utf8"
)

type status uint8

const (
	statusDone    status = iota
	statusYielded        // stopped at tla.Yield
	statusBlocked        // waiting for a mutex
)

// run executes a task until it finishes, yields or blocks. With sync set,
// the task is a helper call and may neither yield nor block.
func (in *Interp) run(t *Task, sync bool) (st status, ret Tuple) {
	outer := in.frame
	in.frame = t
	defer func() { in.frame = outer }()
	p := in.guard(func() { st, ret = in.exec(t, sync) })
	if p == nil && st != statusDone {
		return st, nil
	}
	return statusDone, in.finish(t, ret, p)
}

// exec runs a task's statements, up to its deferred calls.
func (in *Interp) exec(t *Task, sync bool) (status, Tuple) {
	var ret Tuple
	for {
		if len(t.Frames) == 0 {
			return statusDone, ret
		}
		f := t.Frames[len(t.Frames)-1]
		if f.Kind == frameRange && f.PC < 0 {
			// a range over a channel receives at the top of each iteration
			rs := f.Node.(*ast.RangeStmt)
			_, val, ok, blocked := in.commit(t, rs, f.Scopes[0], sync, []CommCase{{Ch: f.RangeX.(*ChanObj)}})
			if blocked {
				return statusBlocked, nil
			}
			if !ok {
				t.Frames = t.Frames[:len(t.Frames)-1]
				continue
			}
			outer := f.Scopes[0]
			body := &Scope{Parent: outer}
			f.Scopes, f.PC = []*Scope{outer, body}, 0
			if rs.Key != nil {
				if rs.Tok == token.DEFINE {
					if id := rs.Key.(*ast.Ident); id.Name != "_" {
						body.define(id.Name, copyValue(val))
					}
				} else {
					in.store(rs.Key, body, val, in.typeOf(rs.X).Underlying().(*types.Chan).Elem())
				}
			}
			continue
		}
		stmts := f.stmts()
		if f.PC >= len(stmts) {
			in.endOfBlock(t)
			continue
		}
		s := stmts[f.PC]
		in.tick(s)
		label := ""
		if l, ok := s.(*ast.LabeledStmt); ok {
			label = l.Label.Name
			s = l.Stmt
		}
		sc := f.body()
		if isComm(s) {
			if _, ok := s.(*ast.SelectStmt); !ok {
				in.noCalls(s)
			}
			chosen, val, ok, blocked := in.commit(t, s, sc, sync, nil)
			if blocked {
				return statusBlocked, nil
			}
			f.PC++
			switch s := s.(type) {
			case *ast.SelectStmt:
				in.selectClause(t, s, sc, label, chosen, val, ok)
			case *ast.SendStmt:
			default:
				in.storeRecv(s, sc, val, ok)
			}
			continue
		}
		switch s := s.(type) {
		case *ast.ExprStmt:
			if call, ok := ast.Unparen(s.X).(*ast.CallExpr); ok {
				if in.m.IsTlaCall(call, "Yield") {
					if sync {
						in.unsupported(s, "tla.Yield can only be called by an action itself, not by a helper function or a rule")
					}
					f.PC++
					t.Line = in.m.Fset.Position(s.Pos()).Line
					return statusYielded, nil
				}
				if sel, what := in.blockingSync(call); sel != nil {
					obj := t.On // a call that was blocked keeps the lock it evaluated
					t.On = nil
					if obj == nil {
						obj = in.syncObj(call, sel, in.m.Selections[sel], sc)
					}
					if in.syncStmt(t, s, what, obj, sync) {
						t.On = obj
						return statusBlocked, nil
					}
					f.PC++
					continue
				}
				if in.isTimeSleep(call) {
					until, pauses := in.sleepUntil(call, sc)
					f.PC++
					if !pauses {
						continue
					}
					if sync {
						in.unsupported(s, "time.Sleep can only be called by an action itself, not by a helper function or a rule")
					}
					t.Line = in.m.Fset.Position(s.Pos()).Line
					t.Until = until
					return statusYielded, nil
				}
			}
			in.evalMulti(s.X, sc)
			f.PC++
		case *ast.AssignStmt:
			in.assign(s, sc)
			f.PC++
		case *ast.IncDecStmt:
			in.incDec(s, sc)
			f.PC++
		case *ast.DeclStmt:
			in.decl(s, sc)
			f.PC++
		case *ast.EmptyStmt:
			f.PC++
		case *ast.ReturnStmt:
			ret = in.returnValues(t, s, sc)
			t.root, t.ftype = t.Frames[0].Scopes[0], funcType(t.Frames[0].Node)
			t.Frames = nil
		case *ast.BlockStmt:
			f.PC++
			t.Frames = append(t.Frames, &Frame{Kind: frameBlock, Node: s, Scopes: []*Scope{{Parent: sc}}})
		case *ast.IfStmt:
			f.PC++
			in.ifStmt(t, s, sc)
		case *ast.ForStmt:
			f.PC++
			loop := &Scope{Parent: sc}
			if s.Init != nil {
				in.simple(s.Init, loop)
			}
			if s.Cond == nil || in.evalBool(s.Cond, loop) {
				t.Frames = append(t.Frames, &Frame{Kind: frameFor, Node: s, Label: label, Scopes: []*Scope{loop, {Parent: loop}}})
			}
		case *ast.RangeStmt:
			f.PC++
			in.rangeStmt(t, s, sc, label)
		case *ast.SwitchStmt:
			f.PC++
			in.switchStmt(t, s, sc, label)
		case *ast.BranchStmt:
			in.branch(t, s)
		case *ast.DeferStmt:
			fn := in.resolve(s.Call, sc)
			if fn.kind == callBuiltin && fn.name != "close" && fn.name != "panic" {
				in.unsupported(s, "deferring the builtin %s", fn.name)
			}
			t.Defers = append(t.Defers, &Deferred{Call: s.Call, Fn: fn, Args: in.args(s.Call, sc)})
			f.PC++
		case *ast.GoStmt:
			in.spawn(s, sc)
			f.PC++
		case *ast.TypeSwitchStmt:
			f.PC++
			in.typeSwitch(t, s, sc, label)
		default:
			in.unsupported(s, "the statement %T", s)
		}
	}
}

func (in *Interp) returnValues(t *Task, s *ast.ReturnStmt, sc *Scope) Tuple {
	if len(s.Results) == 0 {
		return nil
	}
	res := in.signature(t.Frames[0].Node).Results()
	vs, ts := in.evalAll(s.Results, res.Len(), sc)
	vals := Tuple(vs)
	for i := range vals {
		vals[i] = in.assignTo(vals[i], ts[i], res.At(i).Type(), s)
	}
	// Named results: write them back so deferred calls see and may change them.
	names := resultNames(funcType(t.Frames[0].Node))
	if names != nil {
		root := t.Frames[0].Scopes[0]
		for i, n := range names {
			if n != "_" {
				root.define(n, vals[i])
			}
		}
	}
	return vals
}

// signature is the type of a function frame's function.
func (in *Interp) signature(n ast.Node) *types.Signature {
	if lit, ok := n.(*ast.FuncLit); ok {
		return in.m.Info.Types[lit].Type.(*types.Signature)
	}
	return in.m.Info.Defs[n.(*ast.FuncDecl).Name].Type().(*types.Signature)
}

// funcType is the type of a function frame's function.
func funcType(n ast.Node) *ast.FuncType {
	if lit, ok := n.(*ast.FuncLit); ok {
		return lit.Type
	}
	return n.(*ast.FuncDecl).Type
}

func resultNames(ft *ast.FuncType) []string {
	if ft.Results == nil {
		return nil
	}
	var names []string
	for _, f := range ft.Results.List {
		if len(f.Names) == 0 {
			return nil
		}
		for _, n := range f.Names {
			names = append(names, n.Name)
		}
	}
	return names
}

// finish runs the deferred calls and collects the results. p is the panic
// that ended the function's body, if one did. A deferred call may recover
// it, and may panic itself; what no deferred call recovers goes on in the
// caller.
func (in *Interp) finish(t *Task, ret Tuple, p error) Tuple {
	if p != nil && len(t.Frames) > 0 {
		f := t.Frames[0]
		t.root, t.ftype = f.Scopes[0], funcType(f.Node)
		// a recovered function returns its results as they are
		res := in.signature(f.Node).Results()
		for i := 0; i < res.Len() && len(t.Defers) > 0; i++ {
			ret = append(ret, in.Zero(res.At(i).Type(), f.Node))
		}
		t.Frames = nil
	}
	for len(t.Defers) > 0 {
		d := t.Defers[len(t.Defers)-1]
		t.Defers = t.Defers[:len(t.Defers)-1]
		cur := &panicking{err: p}
		if p != nil && (d.Fn.kind == callUser || d.Fn.kind == callLit) {
			in.next = cur
		}
		switch q := in.guard(func() { in.invoke(d.Call, d.Fn, d.Args) }); {
		case q != nil:
			p = replaced(p, q)
		case cur.recovered:
			p = nil
		}
		in.next = nil
	}
	if p != nil {
		panic(p)
	}
	if t.ftype != nil {
		if names := resultNames(t.ftype); names != nil {
			out := make(Tuple, len(names))
			for i, n := range names {
				if s, j := t.root.lookup(n); s != nil {
					out[i] = s.Vals[j]
				}
			}
			return out
		}
	}
	return ret
}

func (in *Interp) endOfBlock(t *Task) {
	f := t.Frames[len(t.Frames)-1]
	switch f.Kind {
	case frameFor:
		in.nextIteration(t, f)
	case frameRange:
		in.nextRange(t, f)
	default:
		if f.Kind == frameFunc {
			t.root, t.ftype = f.Scopes[0], funcType(f.Node)
		}
		t.Frames = t.Frames[:len(t.Frames)-1]
	}
}

func (in *Interp) nextIteration(t *Task, f *Frame) {
	s := f.Node.(*ast.ForStmt)
	// Each iteration has its own loop variables (Go 1.22): a closure made
	// in this iteration keeps this iteration's copy.
	old := f.Scopes[0]
	loop := &Scope{Parent: old.Parent, Names: append([]string(nil), old.Names...), Vals: make([]Value, len(old.Vals))}
	for i, v := range old.Vals {
		loop.Vals[i] = copyValue(v)
	}
	if s.Post != nil {
		in.simple(s.Post, loop)
	}
	if s.Cond == nil || in.evalBool(s.Cond, loop) {
		f.PC = 0
		f.Scopes = []*Scope{loop, {Parent: loop}}
		return
	}
	t.Frames = t.Frames[:len(t.Frames)-1]
}

func (in *Interp) branch(t *Task, s *ast.BranchStmt) {
	label := ""
	if s.Label != nil {
		label = s.Label.Name
	}
	switch s.Tok {
	case token.BREAK:
		for len(t.Frames) > 0 {
			f := t.Frames[len(t.Frames)-1]
			t.Frames = t.Frames[:len(t.Frames)-1]
			if (f.Kind == frameFor || f.Kind == frameRange || f.Kind == frameSwitch) && (label == "" || f.Label == label) {
				return
			}
		}
	case token.CONTINUE:
		for len(t.Frames) > 0 {
			f := t.Frames[len(t.Frames)-1]
			if (f.Kind == frameFor || f.Kind == frameRange) && (label == "" || f.Label == label) {
				if f.Kind == frameFor {
					in.nextIteration(t, f)
				} else {
					in.nextRange(t, f)
				}
				return
			}
			t.Frames = t.Frames[:len(t.Frames)-1]
		}
	case token.FALLTHROUGH:
		f := t.Frames[len(t.Frames)-1]
		f.Clause++
		f.Node = f.Switch.Body.List[f.Clause]
		f.PC = 0
		f.Scopes = []*Scope{f.Scopes[0], {Parent: f.Scopes[0]}}
	default:
		in.unsupported(s, "goto")
	}
}

func (in *Interp) ifStmt(t *Task, s *ast.IfStmt, sc *Scope) {
	var scopes []*Scope
	parent := sc
	for {
		if s.Init != nil {
			init := &Scope{Parent: parent}
			scopes = append(scopes, init)
			in.simple(s.Init, init)
			parent = init
		}
		if in.evalBool(s.Cond, parent) {
			t.Frames = append(t.Frames, &Frame{Kind: frameBlock, Node: s.Body, Scopes: append(scopes, &Scope{Parent: parent})})
			return
		}
		switch e := s.Else.(type) {
		case nil:
			return
		case *ast.BlockStmt:
			t.Frames = append(t.Frames, &Frame{Kind: frameBlock, Node: e, Scopes: append(scopes, &Scope{Parent: parent})})
			return
		case *ast.IfStmt:
			s = e
		}
	}
}

func (in *Interp) switchStmt(t *Task, s *ast.SwitchStmt, sc *Scope, label string) {
	init := &Scope{Parent: sc}
	if s.Init != nil {
		in.simple(s.Init, init)
	}
	var tag Value
	if s.Tag != nil {
		tag = in.eval(s.Tag, init)
	}
	chosen := -1
	def := -1
	for i, c := range s.Body.List {
		clause := c.(*ast.CaseClause)
		if clause.List == nil {
			def = i
			continue
		}
		for _, e := range clause.List {
			if s.Tag == nil {
				if in.evalBool(e, init) {
					chosen = i
				}
			} else if in.compare(e, token.EQL, tag, in.eval(e, init), in.typeOf(s.Tag), in.typeOf(e)).(bool) {
				chosen = i
			}
			if chosen >= 0 {
				break
			}
		}
		if chosen >= 0 {
			break
		}
	}
	if chosen < 0 {
		chosen = def
	}
	if chosen < 0 {
		return
	}
	t.Frames = append(t.Frames, &Frame{Kind: frameSwitch, Node: s.Body.List[chosen], Switch: s, Clause: chosen,
		Label: label, Scopes: []*Scope{init, {Parent: init}}})
}

func (in *Interp) rangeStmt(t *Task, s *ast.RangeStmt, sc *Scope, label string) {
	x := in.eval(s.X, sc)
	f := &Frame{Kind: frameRange, Node: s, Label: label, Idx: -1, Scopes: []*Scope{{Parent: sc}}}
	switch xv := x.(type) {
	case int64:
		f.RangeX = xv
	case SliceVal:
		f.RangeX = xv
	case *ArrayVal:
		f.RangeX = copyValue(xv)
	case string:
		f.RangeX = xv
		for i := range xv {
			f.RangeKeys = append(f.RangeKeys, int64(i))
		}
	case *MapObj:
		f.RangeX = xv
		for _, e := range xv.SortedEntries() {
			f.RangeKeys = append(f.RangeKeys, e.Key)
		}
	case *ChanObj:
		f.RangeX = xv
	case Nil:
		return
	default:
		in.unsupported(s, "ranging over %s", Format(x))
	}
	t.Frames = append(t.Frames, f)
	in.nextRange(t, f)
}

// nextRange moves a range loop to its next item, or ends it.
func (in *Interp) nextRange(t *Task, f *Frame) {
	if _, ok := f.RangeX.(*ChanObj); ok {
		f.PC = -1 // receive the next value first
		return
	}
	s := f.Node.(*ast.RangeStmt)
	for {
		f.Idx++
		var key, val Value
		ok := false
		switch xv := f.RangeX.(type) {
		case int64:
			if int64(f.Idx) < xv {
				key, ok = int64(f.Idx), true
			}
		case SliceVal:
			if f.Idx < xv.Len {
				key, val, ok = int64(f.Idx), xv.Arr.Elems[xv.Off+f.Idx], true
			}
		case *ArrayVal:
			if f.Idx < len(xv.Elems) {
				key, val, ok = int64(f.Idx), xv.Elems[f.Idx], true
			}
		case string:
			if f.Idx < len(f.RangeKeys) {
				pos := f.RangeKeys[f.Idx].(int64)
				r, _ := utf8.DecodeRuneInString(xv[pos:])
				key, val, ok = pos, int64(r), true
			}
		case *MapObj:
			if f.Idx < len(f.RangeKeys) {
				entry := xv.Entries[keyString(f.RangeKeys[f.Idx])]
				if entry == nil {
					continue // deleted during the loop
				}
				key, val, ok = entry.Key, entry.Val, true
			}
		}
		if !ok {
			t.Frames = t.Frames[:len(t.Frames)-1]
			return
		}
		outer := f.Scopes[0]
		body := &Scope{Parent: outer}
		f.Scopes = []*Scope{outer, body}
		f.PC = 0
		assignVar := func(e ast.Expr, v Value, n int) {
			if e == nil {
				return
			}
			if s.Tok == token.DEFINE {
				if id := e.(*ast.Ident); id.Name != "_" {
					body.define(id.Name, copyValue(v))
				}
				return
			}
			in.store(e, body, v, rangeType(in.typeOf(s.X), n))
		}
		assignVar(s.Key, key, 0)
		assignVar(s.Value, val, 1)
		return
	}
}

// rangeType is the type of the key (n is 0) or the value (1) of a range
// over a t.
func rangeType(t types.Type, n int) types.Type {
	switch u := t.Underlying().(type) {
	case *types.Map:
		if n == 0 {
			return u.Key()
		}
		return u.Elem()
	case *types.Slice:
		if n == 1 {
			return u.Elem()
		}
	case *types.Array:
		if n == 1 {
			return u.Elem()
		}
	case *types.Basic:
		if u.Info()&types.IsInteger != 0 {
			return t
		}
		if n == 1 {
			return types.Typ[types.Int32]
		}
	}
	return types.Typ[types.Int]
}

// ---- simple statements ----

func (in *Interp) simple(s ast.Stmt, sc *Scope) {
	switch s := s.(type) {
	case *ast.AssignStmt:
		in.assign(s, sc)
	case *ast.IncDecStmt:
		in.incDec(s, sc)
	case *ast.ExprStmt:
		in.evalMulti(s.X, sc)
	case *ast.DeclStmt:
		in.decl(s, sc)
	default:
		in.unsupported(s, "the statement %T here", s)
	}
}

var opAssign = map[token.Token]token.Token{
	token.ADD_ASSIGN: token.ADD, token.SUB_ASSIGN: token.SUB, token.MUL_ASSIGN: token.MUL,
	token.QUO_ASSIGN: token.QUO, token.REM_ASSIGN: token.REM, token.AND_ASSIGN: token.AND,
	token.OR_ASSIGN: token.OR, token.XOR_ASSIGN: token.XOR, token.SHL_ASSIGN: token.SHL,
	token.SHR_ASSIGN: token.SHR, token.AND_NOT_ASSIGN: token.AND_NOT,
}

func (in *Interp) assign(s *ast.AssignStmt, sc *Scope) {
	if op, ok := opAssign[s.Tok]; ok {
		in.update(s, s.Lhs[0], sc, op, func(Value) Value { return in.eval(s.Rhs[0], sc) })
		return
	}
	places := make([]func(Value, types.Type), len(s.Lhs))
	for i, l := range s.Lhs {
		if id, ok := l.(*ast.Ident); ok && s.Tok == token.DEFINE && (id.Name == "_" || in.m.Info.Defs[id] != nil) {
			continue // a new variable
		}
		places[i] = in.place(l, sc)
	}
	vals, ts := in.evalAll(s.Rhs, len(s.Lhs), sc)
	for i, l := range s.Lhs {
		if s.Tok == token.DEFINE {
			id := l.(*ast.Ident)
			if id.Name == "_" {
				continue
			}
			if in.m.Info.Defs[id] != nil { // a new variable
				sc.define(id.Name, vals[i])
				continue
			}
		}
		places[i](vals[i], ts[i])
	}
}

func (in *Interp) incDec(s *ast.IncDecStmt, sc *Scope) {
	op := token.ADD
	if s.Tok == token.DEC {
		op = token.SUB
	}
	in.update(s, s.X, sc, op, func(cur Value) Value {
		if _, ok := cur.(float64); ok {
			return float64(1)
		}
		return int64(1)
	})
}

func (in *Interp) decl(s *ast.DeclStmt, sc *Scope) {
	gd := s.Decl.(*ast.GenDecl)
	if gd.Tok != token.VAR {
		return // const and type declarations are resolved by the type checker
	}
	for _, spec := range gd.Specs {
		vs := spec.(*ast.ValueSpec)
		vals, ts := in.evalAll(vs.Values, len(vs.Names), sc)
		for i, n := range vs.Names {
			if n.Name == "_" {
				continue
			}
			if i < len(vals) {
				sc.define(n.Name, in.assignTo(vals[i], ts[i], in.m.Info.Defs[n].Type(), n))
			} else {
				sc.define(n.Name, in.Zero(in.m.Info.Defs[n].Type(), n))
			}
		}
	}
}

// isComm reports whether a statement is a channel operation: a send, a
// select, or a statement made of one receive.
func isComm(s ast.Stmt) bool {
	switch s.(type) {
	case *ast.SendStmt, *ast.SelectStmt:
		return true
	}
	return recvExpr(s) != nil
}
