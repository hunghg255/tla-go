package interp

import (
	"go/ast"
	"go/types"
	"strconv"
	"strings"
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
	case isRWMutex(p.Elem()):
		return (*RWMutexObj)(nil), true
	}
	return nil, false
}

// isSyncObj reports whether v is a mutex or a wait group, whose address is
// the object itself.
func isSyncObj(v Value) bool {
	switch v.(type) {
	case *MutexObj, *WaitGroupObj, *RWMutexObj:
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
	t.Op = &ChanOp{Node: s, Chosen: -1, What: "WaitGroup.Wait"}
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

// sync.RWMutex, as package sync runs it (rwmutex.go).
//
// Writers take the inner mutex first. A writer that has it counts the
// readers holding the lock and waits until they have all left; while it
// waits or holds the lock, a new RLock blocks, even though only readers
// hold the lock (Go prefers the writer, so a reader that takes RLock twice
// can deadlock with a writer). Unlock lets every blocked reader in at once,
// then frees the inner mutex for the next writer.

// RWMutexObj is a sync.RWMutex. A *sync.RWMutex is the object itself.
type RWMutexObj struct {
	W       *MutexObj // held by a writer, from Lock until Unlock
	Readers int       // readers that hold the lock or wait for it (Go's readerCount)
	Wait    int       // readers the writer still waits for (Go's readerWait)
	RQ      []int     // readers blocked until the writer unlocks
	Writer  int       // the writer waiting for readers to leave; 0 if none
}

func isRWMutex(t types.Type) bool { return isSyncNamed(t, "RWMutex") }

func (in *Interp) rwMutexCall(call *ast.CallExpr, x ast.Expr, method string, sc *Scope) *callable {
	rw, ok := in.eval(x, sc).(*RWMutexObj)
	if !ok {
		in.unsupported(call, "this RWMutex")
	}
	if rw == nil {
		in.runtimeErr(call, "invalid memory address or nil pointer dereference")
	}
	switch method {
	case "Lock", "Unlock", "RLock", "RUnlock", "TryLock", "TryRLock":
		return &callable{kind: callLib, name: "sync.RWMutex." + method, recv: rw}
	}
	in.unsupported(call, "the method (*sync.RWMutex).%s", method)
	return nil
}

// rwMutexLibrary runs the RWMutex methods where they do not block.
func (in *Interp) rwMutexLibrary(call *ast.CallExpr, name string, a []Value) (Value, bool) {
	const waits = "outside the statements of an action or a goroutine (in a helper function, an init function, a rule or an expression)"
	switch name {
	case "sync.RWMutex.Lock":
		rw := a[0].(*RWMutexObj)
		if rw.W.Held || rw.Readers != 0 {
			in.unsupported(call, "an RWMutex.Lock that waits "+waits)
		}
		rw.W.Held = true
	case "sync.RWMutex.RLock":
		rw := a[0].(*RWMutexObj)
		if rw.W.Held {
			in.unsupported(call, "an RWMutex.RLock that waits "+waits)
		}
		rw.Readers++
	case "sync.RWMutex.Unlock":
		in.rwUnlock(call, a[0].(*RWMutexObj))
	case "sync.RWMutex.RUnlock":
		in.rwRUnlock(call, a[0].(*RWMutexObj))
	case "sync.RWMutex.TryLock":
		rw := a[0].(*RWMutexObj)
		if rw.W.Held || rw.Readers != 0 {
			return false, true
		}
		rw.W.Held = true
		return true, true
	case "sync.RWMutex.TryRLock":
		rw := a[0].(*RWMutexObj)
		if rw.W.Held {
			return false, true
		}
		rw.Readers++
		return true, true
	default:
		return nil, false
	}
	return Tuple{}, true
}

func (in *Interp) rwUnlock(at ast.Node, rw *RWMutexObj) {
	if !rw.W.Held {
		in.runtimeErr(at, "fatal error: sync: Unlock of unlocked RWMutex")
	}
	for _, id := range rw.RQ { // they hold the lock now: Readers counts them already
		in.wake(Waiter{Task: id}, nil, false, false)
	}
	rw.RQ = nil
	rw.W.Held = false
}

func (in *Interp) rwRUnlock(at ast.Node, rw *RWMutexObj) {
	if rw.Readers == 0 {
		in.runtimeErr(at, "fatal error: sync: RUnlock of unlocked RWMutex")
	}
	rw.Readers--
	if rw.W.Held {
		rw.Wait--
		if rw.Wait == 0 && rw.Writer != 0 {
			in.wake(Waiter{Task: rw.Writer}, nil, false, false)
			rw.Writer = 0
		}
	}
}

// rwLockStmt runs a statement rw.Lock() or rw.RLock(). It reports whether
// the call blocks.
func (in *Interp) rwLockStmt(t *Task, s *ast.ExprStmt, rw *RWMutexObj, read, sync bool) bool {
	if op := t.Op; op != nil && op.Node == s {
		t.Op = nil // woken: the lock is the call's now
		return false
	}
	block := func(what string) bool {
		if sync || in.cur == nil {
			in.unsupported(s, "an RWMutex.%s that waits outside the statements of an action or a goroutine (in a helper function, an init function or a rule)", what)
		}
		if t.ID == 0 {
			t.ID = lowestFreeID(in.cur.Tasks)
		}
		t.Line = in.m.Fset.Position(s.Pos()).Line
		return true
	}
	if read {
		rw.Readers++
		if !rw.W.Held {
			return false
		}
		block("RLock")
		rw.RQ = append(rw.RQ, t.ID)
		t.Op = &ChanOp{Node: s, Chosen: -1, What: "RWMutex.RLock"}
		return true
	}
	if rw.W.Held { // another writer: wait for the inner mutex, as for sync.Mutex
		block("Lock")
		t.Waiting = rw.W
		return true
	}
	rw.W.Held = true
	rw.Wait += rw.Readers
	if rw.Wait == 0 {
		return false
	}
	block("Lock")
	rw.Writer = t.ID
	t.Op = &ChanOp{Node: s, Chosen: -1, What: "RWMutex.Lock"}
	return true
}

// rwLockCall returns the RWMutex of a statement rw.Lock() or rw.RLock().
func (in *Interp) rwLockCall(call *ast.CallExpr, sc *Scope) (rw *RWMutexObj, read bool) {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || (sel.Sel.Name != "Lock" && sel.Sel.Name != "RLock") {
		return nil, false
	}
	s := in.m.Info.Selections[sel]
	if s == nil || s.Kind() != types.MethodVal {
		return nil, false
	}
	recv := s.Recv()
	if p, ok := recv.(*types.Pointer); ok {
		recv = p.Elem()
	}
	if !isRWMutex(recv) {
		return nil, false
	}
	return in.rwMutexCall(call, sel.X, sel.Sel.Name, sc).recv.(*RWMutexObj), sel.Sel.Name == "RLock"
}

func formatRWMutex(v *RWMutexObj) string {
	return FormatRWMutex(v.W.Held, v.Wait, v.Readers-len(v.RQ), len(v.RQ))
}

// FormatRWMutex prints an RWMutex from its counters: whether a writer is
// in, how many readers it still waits for, how many readers hold the lock
// and how many wait for it.
func FormatRWMutex(writer bool, wait, holding, waiting int) string {
	readers := func(n int) string {
		if n == 1 {
			return "1 reader"
		}
		return strconv.Itoa(n) + " readers"
	}
	var parts []string
	switch {
	case writer && wait == 0:
		parts = append(parts, "write-locked")
	case writer:
		parts = append(parts, readers(holding), "a writer waiting")
	case holding > 0:
		parts = append(parts, readers(holding))
	}
	if waiting > 0 {
		parts = append(parts, readers(waiting)+" waiting")
	}
	if len(parts) == 0 {
		return "unlocked"
	}
	if len(parts) == 1 && parts[0] == "write-locked" {
		return "write-locked"
	}
	return "rwmutex(" + strings.Join(parts, ", ") + ")"
}
