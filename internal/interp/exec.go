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
func (in *Interp) run(t *Task, sync bool) (status, Tuple) {
	var ret Tuple
	returned := false
	for {
		if len(t.Frames) == 0 {
			return statusDone, in.finish(t, ret, returned)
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
					in.store(rs.Key, body, val)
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
				if rw, read := in.rwLockCall(call, sc); rw != nil {
					if in.rwLockStmt(t, s, rw, read, sync) {
						return statusBlocked, nil
					}
					f.PC++
					continue
				}
				if wg := in.waitCall(call, sc); wg != nil {
					if in.waitStmt(t, s, wg, sync) {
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
				if _, isType := in.m.Info.Types[call.Fun]; !isType || !in.m.Info.Types[call.Fun].IsType() {
					if fn := in.resolveIfMutex(call, sc); fn != nil && fn.kind == callMutexLock {
						mu := fn.recv.(*MutexObj)
						if mu.Held {
							if sync {
								in.unsupported(s, "a mutex.Lock() that waits outside an action's own statements (in a helper or a rule)")
							}
							t.Waiting = mu
							t.Line = in.m.Fset.Position(s.Pos()).Line
							return statusBlocked, nil
						}
						mu.Held = true
						f.PC++
						continue
					}
				}
			}
			in.evalMulti(s.X, sc)
			f.PC++
		case *ast.AssignStmt:
			in.assign(s, sc)
			f.PC++
		case *ast.IncDecStmt:
			v := in.eval(s.X, sc)
			op := token.ADD
			if s.Tok == token.DEC {
				op = token.SUB
			}
			var one Value = int64(1)
			if _, ok := v.(float64); ok {
				one = float64(1)
			}
			in.store(s.X, sc, in.binop(s, op, v, one, in.typeOf(s.X), in.typeOf(s.X)))
			f.PC++
		case *ast.DeclStmt:
			in.decl(s, sc)
			f.PC++
		case *ast.EmptyStmt:
			f.PC++
		case *ast.ReturnStmt:
			ret = in.returnValues(t, s, sc)
			returned = true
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
			if fn.kind == callBuiltin && fn.name != "close" {
				in.unsupported(s, "deferring the builtin %s", fn.name)
			}
			t.Defers = append(t.Defers, &Deferred{Call: s.Call, Fn: fn, Args: in.args(s.Call, sc)})
			f.PC++
		case *ast.GoStmt:
			in.spawn(s, sc)
			f.PC++
		case *ast.TypeSwitchStmt:
			in.unsupported(s, "type switches")
		default:
			in.unsupported(s, "the statement %T", s)
		}
	}
}

// resolveIfMutex resolves a call only when it is a method of sync.Mutex.
func (in *Interp) resolveIfMutex(call *ast.CallExpr, sc *Scope) *callable {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	s := in.m.Info.Selections[sel]
	if s == nil || s.Kind() != types.MethodVal {
		return nil
	}
	recv := s.Recv()
	if p, ok := recv.(*types.Pointer); ok {
		recv = p.Elem()
	}
	if !isMutexType(recv) {
		return nil
	}
	return in.resolve(call, sc)
}

func isMutexType(t types.Type) bool {
	named, ok := t.(*types.Named)
	return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "sync" && named.Obj().Name() == "Mutex"
}

func (in *Interp) returnValues(t *Task, s *ast.ReturnStmt, sc *Scope) Tuple {
	if len(s.Results) == 0 {
		return nil
	}
	var vals Tuple
	if len(s.Results) == 1 {
		if tup, ok := in.evalMulti(s.Results[0], sc).(Tuple); ok {
			vals = tup
		} else {
			vals = Tuple{copyValue(in.eval(s.Results[0], sc))}
		}
	} else {
		for _, r := range s.Results {
			vals = append(vals, copyValue(in.eval(r, sc)))
		}
	}
	if res := in.signature(t.Frames[0].Node).Results(); res.Len() == len(vals) {
		for i := range vals {
			vals[i] = in.typed(vals[i], res.At(i).Type(), s)
		}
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

// finish runs deferred calls and collects the results.
func (in *Interp) finish(t *Task, ret Tuple, returned bool) Tuple {
	var root *Scope
	var ft *ast.FuncType
	if t.root != nil {
		root, ft = t.root, t.ftype
	}
	for len(t.Defers) > 0 {
		d := t.Defers[len(t.Defers)-1]
		t.Defers = t.Defers[:len(t.Defers)-1]
		in.invoke(d.Call, d.Fn, d.Args)
	}
	if ft != nil {
		if names := resultNames(ft); names != nil {
			out := make(Tuple, len(names))
			for i, n := range names {
				if s, j := root.lookup(n); s != nil {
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
			} else if equalValues(tag, in.eval(e, init)) {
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
		assignVar := func(e ast.Expr, v Value) {
			if e == nil {
				return
			}
			if s.Tok == token.DEFINE {
				if id := e.(*ast.Ident); id.Name != "_" {
					body.define(id.Name, copyValue(v))
				}
				return
			}
			in.store(e, body, v)
		}
		assignVar(s.Key, key)
		assignVar(s.Value, val)
		return
	}
}

// ---- simple statements ----

func (in *Interp) simple(s ast.Stmt, sc *Scope) {
	switch s := s.(type) {
	case *ast.AssignStmt:
		in.assign(s, sc)
	case *ast.IncDecStmt:
		v := in.eval(s.X, sc)
		op := token.ADD
		if s.Tok == token.DEC {
			op = token.SUB
		}
		in.store(s.X, sc, in.binop(s, op, v, int64(1), in.typeOf(s.X), in.typeOf(s.X)))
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
		cur := in.eval(s.Lhs[0], sc)
		v := in.binop(s, op, cur, in.eval(s.Rhs[0], sc), in.typeOf(s.Lhs[0]), in.typeOf(s.Lhs[0]))
		in.store(s.Lhs[0], sc, v)
		return
	}
	var vals []Value
	if len(s.Lhs) > 1 && len(s.Rhs) == 1 {
		switch r := ast.Unparen(s.Rhs[0]).(type) {
		case *ast.IndexExpr:
			vals = in.index(r, sc, true).(Tuple)
		case *ast.TypeAssertExpr:
			in.unsupported(r, "type assertions")
		default:
			tup, ok := in.evalMulti(r, sc).(Tuple)
			if !ok || len(tup) != len(s.Lhs) {
				in.unsupported(s, "this assignment")
			}
			vals = tup
		}
	} else {
		for _, r := range s.Rhs {
			vals = append(vals, copyValue(in.eval(r, sc)))
		}
	}
	for i, l := range s.Lhs {
		if s.Tok == token.DEFINE {
			id := l.(*ast.Ident)
			if id.Name == "_" {
				continue
			}
			if in.m.Info.Defs[id] != nil { // a new variable
				sc.define(id.Name, copyValue(vals[i]))
				continue
			}
		}
		in.store(l, sc, vals[i])
	}
}

func (in *Interp) decl(s *ast.DeclStmt, sc *Scope) {
	gd := s.Decl.(*ast.GenDecl)
	if gd.Tok != token.VAR {
		return // const and type declarations are resolved by the type checker
	}
	for _, spec := range gd.Specs {
		vs := spec.(*ast.ValueSpec)
		var vals []Value
		if len(vs.Values) == 1 && len(vs.Names) > 1 {
			vals = in.evalMulti(vs.Values[0], sc).(Tuple)
		} else {
			for _, v := range vs.Values {
				vals = append(vals, copyValue(in.eval(v, sc)))
			}
		}
		for i, n := range vs.Names {
			if n.Name == "_" {
				continue
			}
			if i < len(vals) {
				sc.define(n.Name, in.typed(vals[i], in.m.Info.Defs[n].Type(), n))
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
