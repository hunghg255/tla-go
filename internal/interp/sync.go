package interp

import (
	"go/ast"
	"go/types"
	"strconv"
	"strings"

	"github.com/hunghg255/tla-go/internal/model"
)

// sync.WaitGroup, as package sync runs it.
//
// The counter goes up with Add and down with Done. A Wait while it is
// above zero blocks the call. When the counter reaches zero, every
// blocked Wait is released at once and goes on at its next resume, even
// if the counter goes up again first. In that case Go panics when the
// released Wait returns ("WaitGroup is reused before previous Wait has
// returned"), and so does tla-go.

// WaitGroupObj is a sync.WaitGroup.
type WaitGroupObj struct {
	Count   int
	Waiters []int // the tasks blocked in Wait
	Torn    bool  // a copy made while a call was blocked (see copySync)
}

// SyncPtr is a *sync.Mutex, *sync.RWMutex or *sync.WaitGroup. Obj is nil
// for a nil pointer.
type SyncPtr struct{ Obj Value }

// syncName returns Mutex, RWMutex or WaitGroup when t is that type of
// package sync, and "" otherwise.
func syncName(t types.Type) string {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj().Pkg() == nil || named.Obj().Pkg().Path() != "sync" {
		return ""
	}
	switch name := named.Obj().Name(); name {
	case "Mutex", "RWMutex", "WaitGroup":
		return name
	}
	return ""
}

func isSyncPtr(t types.Type) bool {
	p, ok := t.(*types.Pointer)
	return ok && syncName(p.Elem()) != ""
}

// holdsSync reports whether a value of type t has a lock or a wait group
// inside it.
func holdsSync(t types.Type) bool {
	if syncName(t) != "" {
		return true
	}
	switch u := t.Underlying().(type) {
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if holdsSync(u.Field(i).Type()) {
				return true
			}
		}
	case *types.Array:
		return holdsSync(u.Elem())
	}
	return false
}

func isSyncObj(v Value) bool {
	switch v.(type) {
	case *MutexObj, *WaitGroupObj, *RWMutexObj:
		return true
	}
	return false
}

// copySync copies a lock or a wait group as Go copies its struct: the copy
// starts in the same state and is a lock of its own. Calls blocked on the
// original don't wait for the copy, but Go's counters in it still count
// them, so the copy is marked and can't be used.
func copySync(v Value) Value {
	switch v := v.(type) {
	case *MutexObj:
		return &MutexObj{Held: v.Held}
	case *RWMutexObj:
		return &RWMutexObj{W: &MutexObj{Held: v.W.Held}, Readers: v.Readers, Wait: v.Wait,
			Torn: v.Torn || len(v.RQ) > 0 || v.Writer != 0}
	case *WaitGroupObj:
		return &WaitGroupObj{Count: v.Count, Torn: v.Torn || len(v.Waiters) > 0}
	}
	return v
}

// overwriteSync is mu = v for a lock or a wait group. Pointers to it see
// the new state.
func (in *Interp) overwriteSync(at ast.Node, old, v Value) {
	blocked := false
	if in.cur != nil {
		for _, t := range in.cur.Tasks {
			blocked = blocked || t.On == old
		}
	}
	if blocked {
		in.unsupported(at, "assigning over a lock or a WaitGroup that a call is blocked on")
	}
	switch old := old.(type) {
	case *MutexObj:
		*old = *v.(*MutexObj)
	case *RWMutexObj:
		nv := v.(*RWMutexObj)
		w := old.W
		*w = *nv.W
		*old = *nv
		old.W = w
	case *WaitGroupObj:
		*old = *v.(*WaitGroupObj)
	}
}

// syncMethod returns the type of package sync whose method sel is, also
// when a struct that embeds the type promotes the method.
func syncMethod(sel model.Selection) string {
	if sel == nil || sel.Kind() != types.MethodVal {
		return ""
	}
	recv := sel.Obj().(*types.Func).Type().(*types.Signature).Recv().Type()
	if p, ok := recv.(*types.Pointer); ok {
		recv = p.Elem()
	}
	return syncName(recv)
}

// syncObj evaluates the lock or wait group a method is called on: x in
// x.Lock(), or the field of x that promotes Lock.
func (in *Interp) syncObj(call *ast.CallExpr, f *ast.SelectorExpr, sel model.Selection, sc *Scope) Value {
	v := in.eval(f.X, sc)
	path := sel.Index()
	for _, i := range path[:len(path)-1] {
		v = in.field(call, v, i)
	}
	if p, ok := v.(SyncPtr); ok {
		if p.Obj == nil {
			in.runtimeErr(call, "invalid memory address or nil pointer dereference")
		}
		v = p.Obj
	}
	torn := false
	switch v := v.(type) {
	case *MutexObj:
	case *RWMutexObj:
		torn = v.Torn
	case *WaitGroupObj:
		torn = v.Torn
	default:
		in.unsupported(call, "calling %s on this value", f.Sel.Name)
	}
	if torn {
		in.unsupported(call, "using a copy of an RWMutex or a WaitGroup made while a call was blocked on it")
	}
	return v
}

// syncCall is a call of a method of obj, of the type named typ.
func (in *Interp) syncCall(call *ast.CallExpr, typ, method string, obj Value) *callable {
	switch typ + "." + method {
	case "Mutex.Lock":
		return &callable{kind: callMutexLock, recv: obj}
	case "Mutex.Unlock":
		return &callable{kind: callMutexUnlock, recv: obj}
	case "Mutex.TryLock":
		return &callable{kind: callMutexTryLock, recv: obj}
	case "RWMutex.Lock", "RWMutex.Unlock", "RWMutex.RLock", "RWMutex.RUnlock", "RWMutex.TryLock", "RWMutex.TryRLock",
		"WaitGroup.Add", "WaitGroup.Done", "WaitGroup.Wait", "WaitGroup.Go":
		return &callable{kind: callLib, name: "sync." + typ + "." + method, recv: obj}
	}
	in.unsupported(call, "the method (*sync.%s).%s", typ, method)
	return nil
}

// blockingSync returns the selector of a call that can block in package
// sync, and its name, as in RWMutex.Lock; nil for any other call.
func (in *Interp) blockingSync(call *ast.CallExpr) (*ast.SelectorExpr, string) {
	f, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil, ""
	}
	typ := syncMethod(in.m.Selections[f])
	switch what := typ + "." + f.Sel.Name; what {
	case "Mutex.Lock", "RWMutex.Lock", "RWMutex.RLock", "WaitGroup.Wait":
		return f, what
	}
	return nil, ""
}

// syncStmt runs a statement that can block in package sync. It reports
// whether the call blocks.
func (in *Interp) syncStmt(t *Task, s *ast.ExprStmt, what string, obj Value, sync bool) bool {
	switch what {
	case "RWMutex.Lock", "RWMutex.RLock":
		return in.rwLockStmt(t, s, obj.(*RWMutexObj), what == "RWMutex.RLock", sync)
	case "WaitGroup.Wait":
		return in.waitStmt(t, s, obj.(*WaitGroupObj), sync)
	}
	mu := obj.(*MutexObj)
	if !mu.Held {
		mu.Held = true
		return false
	}
	if sync {
		in.unsupported(s, "a mutex.Lock() that waits outside an action's own statements (in a helper or a rule)")
	}
	t.Waiting = mu
	t.Line = in.m.Fset.Position(s.Pos()).Line
	return true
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
		in.fail(at, crashString, "sync: negative WaitGroup counter")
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
			in.fail(s, crashString, "sync: WaitGroup is reused before previous Wait has returned")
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

// RWMutexObj is a sync.RWMutex.
type RWMutexObj struct {
	W       *MutexObj // held by a writer, from Lock until Unlock
	Readers int       // readers that hold the lock or wait for it (Go's readerCount)
	Wait    int       // readers the writer still waits for (Go's readerWait)
	RQ      []int     // readers blocked until the writer unlocks
	Writer  int       // the writer waiting for readers to leave; 0 if none
	Torn    bool      // a copy made while a call was blocked (see copySync)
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
		in.fail(at, crashFatal, "fatal error: sync: Unlock of unlocked RWMutex")
	}
	for _, id := range rw.RQ { // they hold the lock now: Readers counts them already
		in.wake(Waiter{Task: id}, nil, false, false)
	}
	rw.RQ = nil
	rw.W.Held = false
}

func (in *Interp) rwRUnlock(at ast.Node, rw *RWMutexObj) {
	if rw.Readers == 0 {
		in.fail(at, crashFatal, "fatal error: sync: RUnlock of unlocked RWMutex")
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
