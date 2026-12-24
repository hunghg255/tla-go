package interp

import (
	"encoding/binary"
	"go/ast"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/hunghg255/tla-go/internal/model"
)

// State is one state of the model: its variables and the calls in flight.
type State struct {
	Globals []Value
	Tasks   []*Task
	Calls   []int // per action, how many times it started; nil unless an action has //tla:max_calls
	Clock   int   // how many times time has passed (models that use package time)
}

// Task is an action call paused at a tla.Yield or a mutex.
type Task struct {
	ID      int // the n in [task n]
	Action  int
	Args    []Value
	Frames  []*Frame
	Defers  []*Deferred
	Waiting *MutexObj // the mutex this task is blocked on, if any
	On      Value     // the lock or wait group of the call it is blocked in; Go evaluates it once
	Line    int       // where it is paused, for the trace
	Until   time.Time // in time.Sleep: it goes on once the clock reaches this
	Op      *ChanOp   // the channel statement it is blocked in, if any

	Go    bool           // a goroutine, started by a go statement
	Fresh bool           // a goroutine that has not run yet
	Name  string         // a goroutine's call, as in go worker(1)
	Fair  model.Fairness // the fairness of its steps: its action's, or its goroutine's
	WG    *WaitGroupObj  // wg.Go(f): the wait group it calls Done on when it returns
	GoAt  ast.Node       // the go statement or wg.Go call that started it

	panic *panicking    // a deferred call: the panic it runs in, which its recover stops
	root  *Scope        // set when the function frame ends, to read named results
	ftype *ast.FuncType // the type of the function the task runs
}

type frameKind uint8

const (
	frameFunc frameKind = iota
	frameBlock
	frameFor
	frameRange
	frameSwitch
)

// Frame is one block being executed.
type Frame struct {
	Kind   frameKind
	Node   ast.Node // *ast.FuncDecl, *ast.BlockStmt, *ast.ForStmt, *ast.RangeStmt, *ast.CaseClause
	PC     int
	Scopes []*Scope // scopes this frame owns, outermost first
	Label  string

	// for range loops
	RangeX    Value
	RangeKeys []Value
	Idx       int

	// for switch clauses: the switch statement and the clause index
	Switch *ast.SwitchStmt
	Clause int
}

// Scope holds local variables.
type Scope struct {
	Parent *Scope
	Names  []string
	Vals   []Value
	Refs   []Cell // set in a closure's scope: Names[i] lives at Refs[i]
}

// Cell is one variable: a slot of a scope. A closure refers to the cells
// it captures, so it sees and makes changes, as in Go.
type Cell struct {
	Scope *Scope
	Idx   int
}

// Deferred is a call registered with defer.
type Deferred struct {
	Call *ast.CallExpr
	Fn   *callable
	Args []Value
}

func (s *Scope) lookup(name string) (*Scope, int) {
	for sc := s; sc != nil; sc = sc.Parent {
		for i := len(sc.Names) - 1; i >= 0; i-- {
			if sc.Names[i] == name {
				if sc.Refs != nil {
					return sc.Refs[i].Scope, sc.Refs[i].Idx
				}
				return sc, i
			}
		}
	}
	return nil, -1
}

func (s *Scope) define(name string, v Value) {
	for i, n := range s.Names {
		if n == name {
			s.Vals[i] = v
			return
		}
	}
	s.Names = append(s.Names, name)
	s.Vals = append(s.Vals, v)
}

func (f *Frame) body() *Scope { return f.Scopes[len(f.Scopes)-1] }

func (f *Frame) stmts() []ast.Stmt {
	switch n := f.Node.(type) {
	case *ast.FuncDecl:
		return n.Body.List
	case *ast.FuncLit:
		return n.Body.List
	case *ast.BlockStmt:
		return n.List
	case *ast.ForStmt:
		return n.Body.List
	case *ast.RangeStmt:
		return n.Body.List
	case *ast.CaseClause:
		return n.Body
	case *ast.CommClause:
		return n.Body
	}
	return nil
}

// ---- canonical encoding ----

// encoder writes a state as bytes. Two states encode the same exactly when
// they are the same state: objects are numbered in the order they are
// first reached, so where an object sits in memory does not matter, but
// which names share an object does.
type encoder struct {
	buf   []byte
	ids   map[any]int
	nodes map[ast.Node]int

	slices map[*ArrayObj][]sliceKey // the slices written, by their array
}

func newEncoder(nodes map[ast.Node]int) *encoder {
	return &encoder{slices: map[*ArrayObj][]sliceKey{}, ids: map[any]int{}, nodes: nodes, buf: make([]byte, 0, 64)}
}

func (e *encoder) byte(b byte) { e.buf = append(e.buf, b) }
func (e *encoder) int(n int64) { e.buf = binary.AppendVarint(e.buf, n) }
func (e *encoder) str(s string) {
	e.int(int64(len(s)))
	e.buf = append(e.buf, s...)
}

// seen reports whether obj was written before, writing a back-reference if so.
func (e *encoder) seen(obj any) bool {
	if id, ok := e.ids[obj]; ok {
		e.byte('@')
		e.int(int64(id))
		return true
	}
	e.ids[obj] = len(e.ids)
	return false
}

func (e *encoder) bool(b bool) {
	if b {
		e.byte('1')
	} else {
		e.byte('0')
	}
}

func (e *encoder) time(t time.Time) {
	if t.IsZero() {
		e.byte('0')
		return
	}
	e.byte('1')
	e.int(t.UnixNano())
}

func (e *encoder) waiters(q []Waiter) {
	e.int(int64(len(q)))
	for _, w := range q {
		e.int(int64(w.Task))
		e.int(int64(w.Case))
	}
}

func (e *encoder) value(v Value) {
	switch v := v.(type) {
	case int64:
		e.byte('i')
		e.int(v)
	case uint64:
		e.byte('u')
		e.int(int64(v))
	case float64:
		e.byte('f')
		e.int(int64(math.Float64bits(v)))
	case bool:
		if v {
			e.byte('T')
		} else {
			e.byte('F')
		}
	case string:
		e.byte('s')
		e.str(v)
	case Nil, nil:
		e.byte('n')
	case SliceVal:
		// What the slice shows counts, and which other slices it overlaps.
		// Its capacity does not, so that a queue that is popped and pushed
		// comes back to the same state, and states count as in TLA+.
		e.byte('l')
		if v.Arr == nil || v.Len == 0 {
			e.byte('0')
			return
		}
		if e.seen(sliceKey{v.Arr, v.Off, v.Len}) {
			return
		}
		for _, w := range e.slices[v.Arr] {
			if v.Off < w.off+w.len && w.off < v.Off+v.Len {
				e.byte('%')
				e.int(int64(e.ids[w]))
				e.int(int64(v.Off - w.off))
			}
		}
		e.slices[v.Arr] = append(e.slices[v.Arr], sliceKey{v.Arr, v.Off, v.Len})
		e.int(int64(v.Len))
		for _, x := range v.elems() {
			e.value(x)
		}
	case *ArrayVal:
		e.byte('a')
		if e.seen(v) {
			return
		}
		e.int(int64(len(v.Elems)))
		for _, x := range v.Elems {
			e.value(x)
		}
	case *MapObj:
		e.byte('m')
		if v == nil {
			e.byte('0')
			return
		}
		if e.seen(v) {
			return
		}
		entries := v.SortedEntries()
		e.int(int64(len(entries)))
		for _, en := range entries {
			e.value(en.Key)
			e.value(en.Val)
		}
	case *StructVal:
		e.byte('r')
		if e.seen(v) {
			return
		}
		for _, f := range v.Fields {
			e.value(f)
		}
	case PtrVal:
		e.byte('p')
		if v.Target == nil {
			e.byte('0')
			return
		}
		e.value(v.Target)
	case *ErrorObj:
		e.byte('e')
		if v == nil {
			e.byte('0')
			return
		}
		if e.seen(v) {
			return
		}
		e.str(v.Msg)
		e.bool(v.Runtime)
		e.value(v.Wrap)
	case SyncPtr:
		e.byte('y')
		if v.Obj == nil {
			e.byte('0')
			return
		}
		e.value(v.Obj)
	case *RWMutexObj:
		e.byte('r')
		if e.seen(v) {
			return
		}
		e.value(v.W)
		e.int(int64(v.Readers))
		e.int(int64(v.Wait))
		e.int(int64(len(v.RQ)))
		for _, id := range v.RQ {
			e.int(int64(id))
		}
		e.int(int64(v.Writer))
		e.bool(v.Torn)
	case *WaitGroupObj:
		e.byte('g')
		if v == nil {
			e.byte('0')
			return
		}
		if e.seen(v) {
			return
		}
		e.int(int64(v.Count))
		e.int(int64(len(v.Waiters)))
		for _, id := range v.Waiters {
			e.int(int64(id))
		}
		e.bool(v.Torn)
	case *MutexObj:
		e.byte('x')
		if e.seen(v) {
			return
		}
		if v.Held {
			e.byte('1')
		} else {
			e.byte('0')
		}
	case *ChanObj:
		e.byte('h')
		if v == nil {
			e.byte('0')
			return
		}
		if e.seen(v) {
			return
		}
		e.int(int64(v.Cap))
		e.bool(v.Closed)
		e.int(int64(len(v.Buf)))
		for _, x := range v.Buf {
			e.value(x)
		}
		e.waiters(v.RecvQ)
		e.waiters(v.SendQ)
		if v.Timer != nil {
			e.byte('t')
			e.time(v.Timer.When)
			e.int(int64(v.Timer.Period))
		} else {
			e.byte('-')
		}
	case TimerVal:
		e.byte('k')
		e.bool(v.Ticker)
		e.value(v.Ch)
	case IfaceVal:
		// a copy: no other name leads to what an interface holds
		e.byte('I')
		e.str(v.T.Key)
		e.value(copyValue(v.Val))
	case TimeVal:
		e.byte('z')
		e.int(v.T.Unix())
		e.int(int64(v.T.Nanosecond()))
	case *FuncVal:
		e.byte('c')
		if v.Decl != nil {
			e.int(int64(e.nodes[v.Decl]))
			e.value(v.Recv)
			return
		}
		e.int(int64(e.nodes[v.Lit]))
		e.env(v.Env)
	case Tuple:
		e.byte('t')
		e.int(int64(len(v)))
		for _, x := range v {
			e.value(x)
		}
	default:
		panic("encode: unknown value")
	}
}

// cell writes a variable, or a back-reference to it: a closure and the
// function it was made in may share it.
func (e *encoder) cell(c Cell) {
	if e.seen(c) {
		return
	}
	e.value(c.Scope.Vals[c.Idx])
}

// env writes the variables a closure captured, the only ones it can reach.
func (e *encoder) env(sc *Scope) {
	if sc == nil {
		e.byte('-')
		return
	}
	e.int(int64(len(sc.Refs)))
	for _, r := range sc.Refs {
		e.cell(r)
	}
}

func (e *encoder) task(t *Task) {
	e.int(int64(t.ID))
	e.int(int64(t.Action))
	e.int(int64(len(t.Args)))
	for _, a := range t.Args {
		e.value(a)
	}
	e.int(int64(len(t.Frames)))
	for _, f := range t.Frames {
		e.int(int64(f.Kind))
		e.int(int64(e.nodes[f.Node]))
		e.int(int64(f.PC))
		e.int(int64(f.Idx))
		e.int(int64(f.Clause))
		e.str(f.Label)
		e.value(f.RangeX)
		e.int(int64(len(f.RangeKeys)))
		for _, k := range f.RangeKeys {
			e.value(k)
		}
		e.int(int64(len(f.Scopes)))
		for _, sc := range f.Scopes {
			e.int(int64(len(sc.Names)))
			for i, n := range sc.Names {
				e.str(n)
				e.cell(Cell{sc, i})
			}
		}
	}
	e.int(int64(len(t.Defers)))
	for _, d := range t.Defers {
		e.int(int64(e.nodes[d.Call]))
		e.value(d.Fn.recv)
		e.env(d.Fn.env)
		for _, a := range d.Args {
			e.value(a)
		}
	}
	if t.On != nil {
		e.byte('n')
		e.value(t.On)
	}
	if t.Waiting != nil {
		e.byte('w')
		e.value(t.Waiting)
	} else {
		e.byte('-')
	}
	if !t.Until.IsZero() {
		e.byte('u')
		e.int(t.Until.UnixNano())
	}
	if op := t.Op; op != nil {
		e.byte('o')
		e.int(int64(e.nodes[op.Node]))
		e.int(int64(op.Chosen))
		e.value(op.Val)
		e.bool(op.OK)
		e.bool(op.Closed)
		e.str(op.What)
		e.int(int64(len(op.Cases)))
		for _, c := range op.Cases {
			e.value(c.Ch)
			e.bool(c.Send)
			e.value(c.Val)
		}
	}
	if t.Go {
		e.byte('g')
		e.str(t.Name)
		e.bool(t.Fresh)
		e.value(t.WG)
		e.int(int64(e.nodes[t.GoAt]))
	}
	e.int(int64(t.Fair))
}

// Encode returns the canonical bytes of a state.
func (in *Interp) Encode(s *State) []byte {
	e := newEncoder(in.m.NodeIDs)
	for _, g := range s.Globals {
		e.value(g)
	}
	e.int(int64(len(s.Tasks)))
	for _, t := range s.Tasks {
		e.task(t)
	}
	for _, n := range s.Calls {
		e.int(int64(n))
	}
	e.int(int64(s.Clock))
	return e.buf
}

// EncodeGlobals encodes only the variables, for comparing what changed.
func (in *Interp) EncodeGlobals(s *State) []byte {
	e := newEncoder(in.m.NodeIDs)
	for _, g := range s.Globals {
		e.value(g)
	}
	return e.buf
}

// ---- cloning ----

type sliceKey struct {
	arr      *ArrayObj
	off, len int
}

type cloner struct{ memo map[any]any }

func (c *cloner) value(v Value) Value {
	switch v := v.(type) {
	case SliceVal:
		// The whole backing array is copied once, so slices that share it
		// still do, and append still finds its spare capacity.
		if v.Arr == nil {
			return v
		}
		arr, ok := c.memo[v.Arr].(*ArrayObj)
		if !ok {
			arr = &ArrayObj{Elems: make([]Value, len(v.Arr.Elems))}
			c.memo[v.Arr] = arr
			for i, x := range v.Arr.Elems {
				if x != nil {
					arr.Elems[i] = c.value(x)
				}
			}
		}
		return SliceVal{Arr: arr, Off: v.Off, Len: v.Len, Cap: v.Cap}
	case *ArrayVal:
		if done, ok := c.memo[v]; ok {
			return done.(*ArrayVal)
		}
		out := &ArrayVal{Elems: make([]Value, len(v.Elems))}
		c.memo[v] = out
		for i, x := range v.Elems {
			out.Elems[i] = c.value(x)
		}
		return out
	case *MapObj:
		if v == nil {
			return v
		}
		if done, ok := c.memo[v]; ok {
			return done.(*MapObj)
		}
		out := &MapObj{Entries: make(map[string]*MapEntry, len(v.Entries)), added: v.added}
		c.memo[v] = out
		for k, en := range v.Entries {
			key := c.value(en.Key)
			if holdsPointer(key) {
				k = keyString(key) // the clone of a pointer is another address
			}
			out.Entries[k] = &MapEntry{Key: key, Val: c.value(en.Val), seq: en.seq}
		}
		return out
	case *StructVal:
		if done, ok := c.memo[v]; ok {
			return done.(*StructVal)
		}
		out := &StructVal{Type: v.Type, Fields: make([]Value, len(v.Fields))}
		c.memo[v] = out
		for i, x := range v.Fields {
			out.Fields[i] = c.value(x)
		}
		return out
	case PtrVal:
		if v.Target == nil {
			return v
		}
		return PtrVal{Target: c.value(v.Target).(*StructVal)}
	case *ErrorObj:
		if v == nil {
			return v
		}
		if immutableError(v) {
			return v // shared, so errors.Is keeps matching the same error
		}
		if done, ok := c.memo[v]; ok {
			return done.(*ErrorObj)
		}
		out := &ErrorObj{Msg: v.Msg, Runtime: v.Runtime}
		c.memo[v] = out
		out.Wrap = c.value(v.Wrap)
		return out
	case IfaceVal:
		return IfaceVal{T: v.T, Val: c.value(v.Val)}
	case SyncPtr:
		if v.Obj == nil {
			return v
		}
		return SyncPtr{Obj: c.value(v.Obj)}
	case *RWMutexObj:
		if done, ok := c.memo[v]; ok {
			return done.(*RWMutexObj)
		}
		out := &RWMutexObj{Readers: v.Readers, Wait: v.Wait, RQ: append([]int(nil), v.RQ...), Writer: v.Writer, Torn: v.Torn}
		c.memo[v] = out
		out.W = c.value(v.W).(*MutexObj)
		return out
	case *WaitGroupObj:
		if v == nil {
			return v
		}
		if done, ok := c.memo[v]; ok {
			return done.(*WaitGroupObj)
		}
		out := &WaitGroupObj{Count: v.Count, Waiters: append([]int(nil), v.Waiters...), Torn: v.Torn}
		c.memo[v] = out
		return out
	case *MutexObj:
		if done, ok := c.memo[v]; ok {
			return done.(*MutexObj)
		}
		out := &MutexObj{Held: v.Held}
		c.memo[v] = out
		return out
	case *ChanObj:
		if v == nil {
			return v
		}
		if done, ok := c.memo[v]; ok {
			return done.(*ChanObj)
		}
		out := &ChanObj{Elem: v.Elem, Cap: v.Cap, Closed: v.Closed,
			RecvQ: append([]Waiter(nil), v.RecvQ...), SendQ: append([]Waiter(nil), v.SendQ...)}
		c.memo[v] = out
		out.Buf = c.values(v.Buf)
		if v.Timer != nil {
			t := *v.Timer
			out.Timer = &t
		}
		return out
	case TimerVal:
		return TimerVal{Ch: c.value(v.Ch).(*ChanObj), Ticker: v.Ticker}
	case *FuncVal:
		if done, ok := c.memo[v]; ok {
			return done.(*FuncVal)
		}
		out := &FuncVal{Decl: v.Decl, Lit: v.Lit, Via: v.Via}
		c.memo[v] = out
		out.Recv = c.value(v.Recv)
		out.Env = c.scope(v.Env)
		return out
	case Tuple:
		out := make(Tuple, len(v))
		for i, x := range v {
			out[i] = c.value(x)
		}
		return out
	}
	return v
}

// scope copies a scope once, so the closures that capture its variables
// and the frames that declare them keep sharing them.
func (c *cloner) scope(sc *Scope) *Scope {
	if sc == nil {
		return nil
	}
	if done, ok := c.memo[sc]; ok {
		return done.(*Scope)
	}
	out := &Scope{Names: append([]string(nil), sc.Names...)}
	c.memo[sc] = out
	out.Parent = c.scope(sc.Parent)
	out.Vals = c.values(sc.Vals)
	if sc.Refs != nil {
		out.Refs = make([]Cell, len(sc.Refs))
		for i, r := range sc.Refs {
			out.Refs[i] = Cell{c.scope(r.Scope), r.Idx}
		}
	}
	return out
}

func (c *cloner) values(vs []Value) []Value {
	if vs == nil {
		return nil
	}
	out := make([]Value, len(vs))
	for i, v := range vs {
		out[i] = c.value(v)
	}
	return out
}

func (c *cloner) task(t *Task) *Task {
	out := &Task{ID: t.ID, Action: t.Action, Args: c.values(t.Args), Line: t.Line, Until: t.Until,
		Go: t.Go, Fresh: t.Fresh, Name: t.Name, Fair: t.Fair, GoAt: t.GoAt}
	if t.On != nil {
		out.On = c.value(t.On)
	}
	if t.WG != nil {
		out.WG = c.value(t.WG).(*WaitGroupObj)
	}
	if op := t.Op; op != nil {
		nop := &ChanOp{Node: op.Node, Chosen: op.Chosen, Val: c.value(op.Val), OK: op.OK, Closed: op.Closed, What: op.What}
		for _, cc := range op.Cases {
			nop.Cases = append(nop.Cases, CommCase{Ch: c.value(cc.Ch).(*ChanObj), Send: cc.Send, Val: c.value(cc.Val)})
		}
		out.Op = nop
	}
	for _, f := range t.Frames {
		nf := &Frame{Kind: f.Kind, Node: f.Node, PC: f.PC, Label: f.Label, Idx: f.Idx,
			Switch: f.Switch, Clause: f.Clause, RangeX: c.value(f.RangeX), RangeKeys: c.values(f.RangeKeys)}
		for _, sc := range f.Scopes {
			nf.Scopes = append(nf.Scopes, c.scope(sc))
		}
		out.Frames = append(out.Frames, nf)
	}
	for _, d := range t.Defers {
		fn := *d.Fn
		fn.recv = c.value(fn.recv)
		fn.env = c.scope(fn.env)
		out.Defers = append(out.Defers, &Deferred{Call: d.Call, Fn: &fn, Args: c.values(d.Args)})
	}
	if t.Waiting != nil {
		out.Waiting = c.value(t.Waiting).(*MutexObj)
	}
	return out
}

// Clone deep-copies a state, keeping which names share an object.
func Clone(s *State) *State {
	out, _ := clone(s)
	return out
}

// clone also says which object of s became which.
func clone(s *State) (*State, identity) {
	c := &cloner{memo: map[any]any{}}
	out := &State{Globals: c.values(s.Globals), Calls: append([]int(nil), s.Calls...), Clock: s.Clock}
	for _, t := range s.Tasks {
		out.Tasks = append(out.Tasks, c.task(t))
	}
	return out, c.memo
}

// TaskLabel names a task in a trace, e.g. Buy(2) [task 1].
func (in *Interp) TaskLabel(t *Task) string {
	return in.TaskCall(t) + " [task " + strconv.Itoa(t.ID) + "]"
}

// TaskCall is the call a task runs: Buy(2), or go worker(1).
func (in *Interp) TaskCall(t *Task) string {
	if t.Go {
		return t.Name
	}
	return in.CallLabel(t.Action, t.Args)
}

// ResumeLabel is the label of the step that resumes t.
func (in *Interp) ResumeLabel(t *Task) string {
	id := " [task " + strconv.Itoa(t.ID) + "]"
	switch {
	case t.Go && t.Fresh:
		return t.Name + " starts" + id
	case t.Go:
		return t.Name + " resumes" + id
	case len(t.Args) == 0:
		return in.m.Actions[t.Action].Name + "() resumes" + id
	}
	return in.CallLabel(t.Action, t.Args) + " resumes" + id
}

// CallLabel formats an action call, e.g. Transfer("alice", "bob", 2).
func (in *Interp) CallLabel(action int, args []Value) string {
	var b strings.Builder
	b.WriteString(in.m.Actions[action].Name)
	b.WriteString("(")
	for i, a := range args {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(Format(a))
	}
	b.WriteString(")")
	return b.String()
}

// immutableError reports whether an error and everything it wraps are
// plain errors, which never change once made.
func immutableError(e *ErrorObj) bool {
	for cur := e; cur != nil; {
		switch w := cur.Wrap.(type) {
		case nil, Nil:
			return true
		case *ErrorObj:
			cur = w
		default:
			return false
		}
	}
	return true
}
