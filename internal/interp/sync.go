package interp

import (
	"go/ast"
	"go/types"
	"strconv"
)

// sync.WaitGroup, as package sync runs it.
//
// The counter goes up with Add and down with Done. A Wait while it is
// above zero blocks the call. When the counter reaches zero, every
// blocked Wait is released at once and goes on at its next resume, even
// if the counter goes up again first. In that case Go panics when the
// released Wait returns ("WaitGroup is reused before previous Wait has
// returned"), and so does tla-go.

// WaitGroupObj is a sync.WaitGroup. A *sync.WaitGroup is the object itself.
type WaitGroupObj struct {
	Count   int
	Waiters []int // the tasks blocked in Wait
}

func isSyncNamed(t types.Type, name string) bool {
	named, ok := t.(*types.Named)
	return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "sync" && named.Obj().Name() == name
}

// isWaitGroup reports whether t is sync.WaitGroup.
func isWaitGroup(t types.Type) bool { return isSyncNamed(t, "WaitGroup") }

// syncPtrZero returns the nil of *sync.Mutex or *sync.WaitGroup, which are
// the objects themselves.
func syncPtrZero(t types.Type) (Value, bool) {
	p, ok := t.(*types.Pointer)
	if !ok {
		return nil, false
	}
	switch {
	case isSyncNamed(p.Elem(), "Mutex"):
		return (*MutexObj)(nil), true
	case isWaitGroup(p.Elem()):
		return (*WaitGroupObj)(nil), true
	}
	return nil, false
}

// isSyncObj reports whether v is a mutex or a wait group, whose address is
// the object itself.
func isSyncObj(v Value) bool {
	switch v.(type) {
	case *MutexObj, *WaitGroupObj:
		return true
	}
	return false
}

// waitGroupCall resolves wg.Add, wg.Done, wg.Wait and wg.Go.
func (in *Interp) waitGroupCall(call *ast.CallExpr, x ast.Expr, method string, sc *Scope) *callable {
	wg, ok := in.eval(x, sc).(*WaitGroupObj)
	if !ok {
		in.unsupported(call, "this WaitGroup")
	}
	if wg == nil {
		in.runtimeErr(call, "invalid memory address or nil pointer dereference")
	}
	switch method {
	case "Add", "Done", "Wait", "Go":
		return &callable{kind: callLib, name: "sync.WaitGroup." + method, recv: wg}
	}
	in.unsupported(call, "the method (*sync.WaitGroup).%s", method)
	return nil
}

// waitGroupLibrary runs the WaitGroup methods that never block.
func (in *Interp) waitGroupLibrary(call *ast.CallExpr, name string, a []Value) (Value, bool) {
	switch name {
	case "sync.WaitGroup.Add":
		in.addWaitGroup(call, a[0].(*WaitGroupObj), int(a[1].(int64)))
	case "sync.WaitGroup.Done":
		in.addWaitGroup(call, a[0].(*WaitGroupObj), -1)
	case "sync.WaitGroup.Wait":
		if a[0].(*WaitGroupObj).Count > 0 {
			in.unsupported(call, "a WaitGroup.Wait that waits outside the statements of an action or a goroutine (in a helper function, an init function, a rule or an expression)")
		}
	case "sync.WaitGroup.Go":
		wg := a[0].(*WaitGroupObj)
		in.addWaitGroup(call, wg, 1)
		in.spawnFunc(call, a[1], wg)
	default:
		return nil, false
	}
	return Tuple{}, true
}

func (in *Interp) addWaitGroup(at ast.Node, wg *WaitGroupObj, delta int) {
	wg.Count += delta
	if wg.Count < 0 {
		in.runtimeErr(at, "sync: negative WaitGroup counter")
	}
	if wg.Count == 0 {
		for _, id := range wg.Waiters {
			in.wake(Waiter{Task: id}, nil, false, false)
		}
		wg.Waiters = nil
	}
}

// waitStmt runs a statement wg.Wait(). It reports whether the call blocks.
func (in *Interp) waitStmt(t *Task, s *ast.ExprStmt, wg *WaitGroupObj, sync bool) bool {
	if op := t.Op; op != nil && op.Node == s {
		t.Op = nil
		if wg.Count != 0 || len(wg.Waiters) > 0 {
			in.runtimeErr(s, "sync: WaitGroup is reused before previous Wait has returned")
		}
		return false
	}
	if wg.Count == 0 {
		return false
	}
	if sync || in.cur == nil {
		in.unsupported(s, "a WaitGroup.Wait that waits outside the statements of an action or a goroutine (in a helper function, an init function or a rule)")
	}
	if t.ID == 0 {
		t.ID = lowestFreeID(in.cur.Tasks)
	}
	wg.Waiters = append(wg.Waiters, t.ID)
	t.Op = &ChanOp{Node: s, Chosen: -1}
	t.Line = in.m.Fset.Position(s.Pos()).Line
	return true
}

// waitCall returns the wait group of a statement wg.Wait(), or nil.
func (in *Interp) waitCall(call *ast.CallExpr, sc *Scope) *WaitGroupObj {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Wait" {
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
	if !isWaitGroup(recv) {
		return nil
	}
	return in.waitGroupCall(call, sel.X, "Wait", sc).recv.(*WaitGroupObj)
}

func formatWaitGroup(v *WaitGroupObj) string {
	return "waitgroup(" + strconv.Itoa(v.Count) + ")"
}
