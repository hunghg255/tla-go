package interp

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
	"strings"
	"time"
)

// Channels, select, go statements and timers, as Go's runtime runs them.
//
// A channel keeps the runtime's queues: the calls blocked sending to it and
// receiving from it, oldest first. The call that arrives second completes
// both sides, as in the runtime: a send to a channel with a blocked
// receiver hands the value over, a receive from a channel with a blocked
// sender takes its value (and, if the channel has a buffer, moves the
// sender's value into it), and close wakes every blocked call. A call
// woken this way goes on at its next resume; a blocked call never retries
// on its own.
//
// Timers follow Go 1.23 and later: their channels are synchronous, a
// receive gets a value only once the timer has expired, and Stop and Reset
// leave no stale value. A timer fires at a "time passes" step for the call
// blocked on it, or when a call receives from it after it has expired.

// ChanObj is a channel. Two names for one channel share the object.
type ChanObj struct {
	Elem   types.Type // for the zero value a closed channel gives
	Cap    int
	Buf    []Value
	Closed bool
	RecvQ  []Waiter // calls blocked receiving, oldest first
	SendQ  []Waiter // calls blocked sending, oldest first
	Timer  *Timer   // set for the channel of a time.Timer or time.Ticker
}

// Waiter is a blocked call: its task and the case of its statement.
type Waiter struct{ Task, Case int }

// Timer is the runtime timer behind a timer channel.
type Timer struct {
	When   time.Time     // when it expires; zero when stopped, or after a one-shot timer fired
	Period time.Duration // a ticker's period; 0 for a one-shot timer
}

// TimerVal is a *time.Timer or a *time.Ticker: its channel, which holds the
// timer. A nil one has no channel.
type TimerVal struct {
	Ch     *ChanObj
	Ticker bool
}

// CommCase is one case of a channel statement, its operands evaluated
// once, when the statement starts, as in Go.
type CommCase struct {
	Ch   *ChanObj // nil: a nil channel, never ready
	Send bool
	Val  Value // the value sent
}

// ChanOp is the channel statement a task is blocked in.
type ChanOp struct {
	Node   ast.Node // the statement
	Cases  []CommCase
	Chosen int   // the case another step completed; -1 while blocked
	Val    Value // the value received
	OK     bool
	Closed bool   // a send woken by close: it panics when the task goes on
	What   string // a call of package sync that blocks (WaitGroup.Wait, RWMutex.Lock...); "" for a channel statement
}

// ready reports whether a timer has expired at now.
func (t *Timer) ready(now time.Time) bool { return !t.When.IsZero() && !now.Before(t.When) }

// fire takes the timer's value at now and moves the timer on: a ticker to
// its next tick, skipping the ticks no one received (as the runtime does,
// with lateness now - When), a one-shot timer to stopped.
func (t *Timer) fire(now time.Time) Value {
	v := TimeVal{t.When}
	if t.Period > 0 {
		late := now.Sub(t.When)
		t.When = t.When.Add(t.Period * (1 + late/t.Period))
	} else {
		t.When = time.Time{}
	}
	return v
}

// ---- choices ----

// Branch is one way a step can go. A select with several ready cases, or
// timers that fire together, give one branch per choice.
type Branch struct {
	Step    *Step
	Err     error
	Choices []int
}

// ChoiceNeeded is a schedule step whose choices do not fit the step: one
// it makes that the schedule does not give, or one too many.
type ChoiceNeeded struct {
	N, At int
	Made  int // set when the schedule gives more choices than the step makes
}

func (e *ChoiceNeeded) Error() string {
	if e.Made > 0 || e.N == 0 {
		return fmt.Sprintf("this step makes %d choices, not %d", e.Made, e.At)
	}
	return fmt.Sprintf("this step chooses among %d ways (a select with several ready cases, or timers that fire together); write it with \"choosing\" and one number per choice, the %s from 0 to %d", e.N, ordinal(e.At+1), e.N-1)
}

func ordinal(n int) string {
	switch n {
	case 1:
		return "first"
	case 2:
		return "second"
	case 3:
		return "third"
	}
	return strconv.Itoa(n) + "th"
}

// choose picks one of n ways. The search tries every way in turn; a
// schedule gives the ways it took.
func (in *Interp) choose(n int) int {
	pos := in.choicePos
	in.choicePos++
	in.arity = append(in.arity, n)
	if pos < len(in.choices) {
		if c := in.choices[pos]; c < n {
			return c
		}
		panic(&ChoiceNeeded{N: n, At: pos})
	}
	if in.fixed {
		panic(&ChoiceNeeded{N: n, At: pos})
	}
	in.choices = append(in.choices, 0)
	return 0
}

// branches runs a step once per sequence of choices it can make.
func (in *Interp) branches(f func() (*Step, error)) []Branch {
	var out []Branch
	var prefix []int
	for {
		in.choices, in.choicePos, in.arity, in.fixed = prefix, 0, nil, false
		step, err := f()
		used := append([]int(nil), in.choices[:in.choicePos]...)
		if step != nil {
			step.Call.Choices = used
		}
		out = append(out, Branch{Step: step, Err: err, Choices: used})
		k := len(used) - 1
		for k >= 0 && used[k]+1 >= in.arity[k] {
			k--
		}
		if k < 0 {
			return out
		}
		prefix = append(used[:k:k], used[k]+1)
	}
}

// with runs a step with the choices a schedule gives.
func (in *Interp) with(choices []int, f func() (*Step, error)) (*Step, error) {
	in.choices, in.choicePos, in.arity, in.fixed = append([]int(nil), choices...), 0, nil, true
	step, err := f()
	if err == nil && in.choicePos < len(choices) {
		return nil, &ChoiceNeeded{At: len(choices), Made: in.choicePos}
	}
	if step != nil {
		step.Call.Choices = append([]int(nil), choices...)
	}
	return step, err
}

// ---- channel statements ----

// recvExpr returns the receive a statement is made of (<-ch, x := <-ch,
// v, ok = <-ch, var x = <-ch), or nil.
func recvExpr(s ast.Stmt) *ast.UnaryExpr {
	var e ast.Expr
	switch s := s.(type) {
	case *ast.ExprStmt:
		e = s.X
	case *ast.AssignStmt:
		if len(s.Rhs) == 1 && (s.Tok == token.DEFINE || s.Tok == token.ASSIGN) {
			e = s.Rhs[0]
		}
	case *ast.DeclStmt:
		if gd, ok := s.Decl.(*ast.GenDecl); ok && gd.Tok == token.VAR && len(gd.Specs) == 1 {
			if vs := gd.Specs[0].(*ast.ValueSpec); len(vs.Values) == 1 {
				e = vs.Values[0]
			}
		}
	}
	if u, ok := ast.Unparen(e).(*ast.UnaryExpr); ok && u.Op == token.ARROW {
		return u
	}
	return nil
}

func (in *Interp) chanOf(e ast.Expr, sc *Scope) *ChanObj {
	switch v := in.eval(e, sc).(type) {
	case *ChanObj:
		return v
	case Nil:
		return nil
	}
	in.unsupported(e, "this channel")
	return nil
}

// cases evaluates the operands of a channel statement, in source order.
func (in *Interp) cases(s ast.Stmt, sc *Scope) (cases []CommCase, hasDefault bool) {
	one := func(c ast.Stmt) CommCase {
		if send, ok := c.(*ast.SendStmt); ok {
			ch := in.chanOf(send.Chan, sc)
			et := in.typeOf(send.Chan).Underlying().(*types.Chan).Elem()
			return CommCase{Ch: ch, Send: true, Val: in.evalTo(send.Value, sc, et)}
		}
		r := recvExpr(c)
		if r == nil {
			in.unsupported(c, "this select case")
		}
		return CommCase{Ch: in.chanOf(r.X, sc)}
	}
	if sel, ok := s.(*ast.SelectStmt); ok {
		for _, c := range sel.Body.List {
			cc := c.(*ast.CommClause)
			if cc.Comm == nil {
				hasDefault = true
				cases = append(cases, CommCase{}) // never ready; keeps the clause numbers
				continue
			}
			cases = append(cases, one(cc.Comm))
		}
		return cases, hasDefault
	}
	return []CommCase{one(s)}, false
}

// commit runs a channel statement: it completes one ready case, takes the
// default, or blocks. A blocked task finds its statement completed when it
// resumes. chosen is -1 for the default.
func (in *Interp) commit(t *Task, s ast.Stmt, sc *Scope, sync bool, pre []CommCase) (chosen int, val Value, ok, blocked bool) {
	if op := t.Op; op != nil && op.Node == s {
		t.Op = nil
		if op.Closed {
			in.fail(s, crashPlain, "send on closed channel")
		}
		return op.Chosen, op.Val, op.OK, false
	}
	if in.cur == nil {
		in.unsupported(s, "channel operations in a rule")
	}
	cases, hasDefault := pre, false
	if cases == nil {
		cases, hasDefault = in.cases(s, sc)
	}
	var ready []int
	for i, c := range cases {
		if in.ready(c) {
			ready = append(ready, i)
		}
	}
	if len(ready) > 0 {
		i := ready[0]
		if len(ready) > 1 {
			i = ready[in.choose(len(ready))] // Go picks uniformly among them
		}
		v, ok := in.perform(s, cases[i])
		return i, v, ok, false
	}
	if hasDefault {
		return -1, nil, false, false
	}
	if sync {
		in.unsupported(s, "a channel operation that waits outside the statements of an action or a goroutine (in a helper function, an init function or a rule)")
	}
	if t.ID == 0 {
		t.ID = lowestFreeID(in.cur.Tasks)
	}
	op := &ChanOp{Node: s, Cases: cases, Chosen: -1}
	for i, c := range cases {
		if c.Ch == nil {
			continue
		}
		w := Waiter{Task: t.ID, Case: i}
		if c.Send {
			c.Ch.SendQ = append(c.Ch.SendQ, w)
		} else {
			c.Ch.RecvQ = append(c.Ch.RecvQ, w)
		}
	}
	t.Op = op
	t.Line = in.m.Fset.Position(s.Pos()).Line
	return 0, nil, false, true
}

func (in *Interp) ready(c CommCase) bool {
	ch := c.Ch
	switch {
	case ch == nil:
		return false
	case c.Send:
		return ch.Closed || len(ch.RecvQ) > 0 || len(ch.Buf) < ch.Cap
	case ch.Timer != nil:
		return ch.Timer.ready(in.now())
	}
	return len(ch.SendQ) > 0 || len(ch.Buf) > 0 || ch.Closed
}

// perform completes a ready case, in the order of the runtime's chansend
// and chanrecv.
func (in *Interp) perform(at ast.Node, c CommCase) (Value, bool) {
	ch := c.Ch
	if c.Send {
		if ch.Closed {
			in.fail(at, crashPlain, "send on closed channel")
		}
		if len(ch.RecvQ) > 0 {
			in.wake(ch.RecvQ[0], c.Val, true, false)
			return nil, false
		}
		ch.Buf = append(ch.Buf, c.Val)
		return nil, false
	}
	if ch.Timer != nil {
		return ch.Timer.fire(in.now()), true
	}
	if len(ch.SendQ) > 0 {
		w := ch.SendQ[0]
		sent := in.waiting(w).Op.Cases[w.Case].Val
		var v Value
		if ch.Cap == 0 {
			v = sent
		} else {
			v = ch.Buf[0]
			ch.Buf = append(ch.Buf[1:], sent)
		}
		in.wake(w, nil, false, false)
		return v, true
	}
	if len(ch.Buf) > 0 {
		v := ch.Buf[0]
		ch.Buf = ch.Buf[1:]
		return v, true
	}
	return in.Zero(ch.Elem, at), false // closed
}

// waiting finds the blocked task a waiter names.
func (in *Interp) waiting(w Waiter) *Task {
	for _, t := range in.cur.Tasks {
		if t.ID == w.Task && t.Op != nil {
			return t
		}
	}
	panic(fmt.Sprintf("interp: no blocked task %d", w.Task))
}

// wake completes a blocked statement with case w.Case, and takes the task
// out of every queue it waits in.
func (in *Interp) wake(w Waiter, val Value, ok, closed bool) {
	t := in.waiting(w)
	op := t.Op
	op.Chosen, op.Val, op.OK, op.Closed = w.Case, val, ok, closed
	for _, c := range op.Cases {
		if c.Ch != nil {
			c.Ch.RecvQ = dropWaiter(c.Ch.RecvQ, w.Task)
			c.Ch.SendQ = dropWaiter(c.Ch.SendQ, w.Task)
		}
	}
}

func dropWaiter(q []Waiter, task int) []Waiter {
	var out []Waiter
	for _, w := range q {
		if w.Task != task {
			out = append(out, w)
		}
	}
	return out
}

// closeChan is close(ch): every blocked receiver gets the zero value and
// false, every blocked sender panics when it goes on.
func (in *Interp) closeChan(at ast.Node, v Value) {
	ch, _ := v.(*ChanObj)
	if ch == nil {
		in.fail(at, crashPlain, "close of nil channel")
	}
	if ch.Closed {
		in.fail(at, crashPlain, "close of closed channel")
	}
	ch.Closed = true
	for len(ch.RecvQ) > 0 {
		in.wake(ch.RecvQ[0], in.Zero(ch.Elem, at), false, false)
	}
	for len(ch.SendQ) > 0 {
		in.wake(ch.SendQ[0], nil, false, true)
	}
}

// makeChan is make(chan T, n).
func (in *Interp) makeChan(call *ast.CallExpr, t *types.Chan, sc *Scope) Value {
	n := int64(0)
	if len(call.Args) > 1 {
		n = in.evalInt(call.Args[1], sc)
	}
	if n < 0 {
		in.fail(call, crashPlain, "makechan: size out of range")
	}
	return &ChanObj{Elem: t.Elem(), Cap: int(n)}
}

// ---- statements ----

// recvStmt completes a receive statement: it stores what was received.
func (in *Interp) storeRecv(s ast.Stmt, sc *Scope, val Value, ok bool) {
	vals := []Value{val, ok}
	ts := []types.Type{in.typeOf(recvExpr(s).X).Underlying().(*types.Chan).Elem(), types.Typ[types.Bool]}
	switch s := s.(type) {
	case *ast.AssignStmt:
		in.assignValues(s.Lhs, s.Tok, vals, ts, sc)
	case *ast.DeclStmt:
		vs := s.Decl.(*ast.GenDecl).Specs[0].(*ast.ValueSpec)
		for i, n := range vs.Names {
			if n.Name != "_" {
				sc.define(n.Name, in.assignTo(copyValue(vals[i]), ts[i], in.m.Info.Defs[n].Type(), n))
			}
		}
	}
}

// assignValues assigns received values: = stores, := declares the new names.
func (in *Interp) assignValues(lhs []ast.Expr, tok token.Token, vals []Value, ts []types.Type, sc *Scope) {
	for i, l := range lhs {
		if id, ok := l.(*ast.Ident); ok && id.Name == "_" {
			continue
		}
		if tok == token.DEFINE {
			id := l.(*ast.Ident)
			if obj := in.m.Info.Defs[id]; obj != nil {
				sc.define(id.Name, copyValue(vals[i]))
				continue
			}
		}
		in.store(l, sc, vals[i], ts[i])
	}
}

// noCalls refuses a receive whose targets call functions: Go evaluates them
// before the receive waits, and tla-go stores the value after.
func (in *Interp) noCalls(s ast.Stmt) {
	as, ok := s.(*ast.AssignStmt)
	if !ok {
		return
	}
	for _, l := range as.Lhs {
		ast.Inspect(l, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if tv, ok := in.m.Info.Types[call.Fun]; !ok || !tv.IsType() {
					in.unsupported(call, "a function call in the target of a receive")
				}
			}
			return true
		})
	}
}

// selectClause enters the clause a select chose, receiving into its
// variables first.
func (in *Interp) selectClause(t *Task, s *ast.SelectStmt, sc *Scope, label string, chosen int, val Value, ok bool) {
	idx := chosen
	if chosen < 0 {
		for i, c := range s.Body.List {
			if c.(*ast.CommClause).Comm == nil {
				idx = i
			}
		}
	}
	cc := s.Body.List[idx].(*ast.CommClause)
	scope := &Scope{Parent: sc}
	if chosen >= 0 && recvExpr(cc.Comm) != nil {
		in.storeRecv(cc.Comm, scope, val, ok)
	}
	t.Frames = append(t.Frames, &Frame{Kind: frameSwitch, Node: cc, Label: label, Scopes: []*Scope{scope, {Parent: scope}}})
}

// ---- goroutines ----

// spawn runs a go statement: the function and its arguments are evaluated
// now, and the call becomes a task that starts at a later step.
func (in *Interp) spawn(s *ast.GoStmt, sc *Scope) {
	if in.cur == nil {
		in.unsupported(s, "a go statement in a rule")
	}
	in.startGoroutine(s, s.Call, in.resolve(s.Call, sc), in.args(s.Call, sc), nil)
}

// spawnFunc runs wg.Go(f): f on a goroutine that calls wg.Done when it
// returns.
func (in *Interp) spawnFunc(call *ast.CallExpr, f Value, wg *WaitGroupObj) {
	if in.cur == nil {
		in.unsupported(call, "WaitGroup.Go in a rule")
	}
	in.startGoroutine(call, call, in.funcCallable(call, f), nil, wg)
}

// startGoroutine adds a task for a goroutine to the state being built. A
// goroutine is as fair as the call that starts it, unless its function
// has a fairness directive of its own.
func (in *Interp) startGoroutine(s ast.Node, at *ast.CallExpr, fn *callable, args []Value, wg *WaitGroupObj) {
	parent := in.running
	var node ast.Node
	var name string
	var recv Value
	var env *Scope
	switch fn.kind {
	case callUser:
		if fn.decl.Body == nil {
			in.unsupported(s, "the function %s has no body", fn.decl.Name.Name)
		}
		node, recv, name = fn.decl, fn.recv, fn.decl.Name.Name
	case callLit:
		node, env, name = fn.lit, fn.env, "func"
	default:
		in.unsupported(s, "go %s: a goroutine must run a function of the model or a function literal", fn.name)
	}
	t := in.newCallTask(node, recv, args, at, env)
	t.WG = wg
	t.GoAt = s
	t.Go = true
	t.Fresh = true
	t.Action = -1
	if parent != nil {
		t.Action, t.Fair = parent.Action, parent.Fair
	}
	if decl, ok := node.(*ast.FuncDecl); ok {
		if f, ok := in.m.GoFairness[decl]; ok {
			t.Fair = f
		}
	}
	var b strings.Builder
	b.WriteString("go " + name + "(")
	for i, a := range args {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(argLabel(a))
	}
	b.WriteString(")")
	t.Name = b.String()
	t.Line = in.m.Fset.Position(s.Pos()).Line
	t.ID = lowestFreeID(in.cur.Tasks)
	if parent != nil && parent.ID == t.ID {
		t.ID = lowestFreeID(append(in.cur.Tasks, parent))
	}
	in.cur.Tasks = append(in.cur.Tasks, t)
}

// ---- timers ----

func (in *Interp) newTimer(d time.Duration, period time.Duration) *ChanObj {
	return &ChanObj{Elem: types.Universe.Lookup("int").Type(), Timer: &Timer{When: in.now().Add(d), Period: period}}
}

func (in *Interp) timerArg(call *ast.CallExpr, v Value) *ChanObj {
	tv, ok := v.(TimerVal)
	if !ok || tv.Ch == nil {
		in.runtimeErr(call, "invalid memory address or nil pointer dereference")
	}
	return tv.Ch
}

// timerLibrary runs the timer functions of package time.
func (in *Interp) timerLibrary(call *ast.CallExpr, name string, a []Value) (Value, bool) {
	switch name {
	case "time.After":
		return in.newTimer(durArg(a[0]), 0), true
	case "time.NewTimer":
		return TimerVal{Ch: in.newTimer(durArg(a[0]), 0)}, true
	case "time.NewTicker":
		if durArg(a[0]) <= 0 {
			in.fail(call, crashString, "non-positive interval for NewTicker")
		}
		return TimerVal{Ch: in.newTimer(durArg(a[0]), durArg(a[0])), Ticker: true}, true
	case "time.Tick":
		if durArg(a[0]) <= 0 {
			return Nil{}, true
		}
		return in.newTimer(durArg(a[0]), durArg(a[0])), true
	case "time.AfterFunc":
		in.unsupported(call, "time.AfterFunc; start a goroutine that receives from time.After instead")
	case "time.Timer.Stop":
		t := in.timerArg(call, a[0]).Timer
		pending := !t.When.IsZero()
		t.When = time.Time{}
		return pending, true
	case "time.Timer.Reset":
		ch := in.timerArg(call, a[0])
		pending := !ch.Timer.When.IsZero()
		ch.Timer.When = in.now().Add(durArg(a[1]))
		in.fireWaiting(ch, in.now())
		return pending, true
	case "time.Ticker.Stop":
		in.timerArg(call, a[0]).Timer.When = time.Time{}
		return Tuple{}, true
	case "time.Ticker.Reset":
		ch := in.timerArg(call, a[0])
		if durArg(a[1]) <= 0 {
			in.fail(call, crashString, "non-positive interval for Ticker.Reset")
		}
		ch.Timer.When, ch.Timer.Period = in.now().Add(durArg(a[1])), durArg(a[1])
		return Tuple{}, true
	}
	return nil, false
}

// fireWaiting fires an expired timer for the calls blocked on it, oldest
// first, at the moments it expires: a ticker may fire for several.
func (in *Interp) fireWaiting(ch *ChanObj, now time.Time) {
	for ch.Timer.ready(now) && len(ch.RecvQ) > 0 {
		at := ch.Timer.When
		in.wake(ch.RecvQ[0], ch.Timer.fire(at), true, false)
	}
}

// fireTimers fires, in the order they expire, the timers that expired up
// to now and have a call blocked on them. Timers that expire at the same
// moment fire in any order.
func (in *Interp) fireTimers(now time.Time) {
	for {
		var due []*ChanObj
		for _, t := range in.cur.Tasks {
			if t.Op == nil || t.Op.Chosen >= 0 {
				continue
			}
			for _, c := range t.Op.Cases {
				if ch := c.Ch; ch != nil && ch.Timer != nil && ch.Timer.ready(now) && len(ch.RecvQ) > 0 && !hasChan(due, ch) {
					due = append(due, ch)
				}
			}
		}
		if len(due) == 0 {
			return
		}
		first := due[0].Timer.When
		for _, ch := range due {
			if ch.Timer.When.Before(first) {
				first = ch.Timer.When
			}
		}
		var at []*ChanObj
		for _, ch := range due {
			if ch.Timer.When.Equal(first) {
				at = append(at, ch)
			}
		}
		ch := at[0]
		if len(at) > 1 {
			ch = at[in.choose(len(at))]
		}
		in.wake(ch.RecvQ[0], ch.Timer.fire(first), true, false)
	}
}

func hasChan(list []*ChanObj, ch *ChanObj) bool {
	for _, c := range list {
		if c == ch {
			return true
		}
	}
	return false
}

// formatChan prints a channel: its buffer, capacity and whether it is
// closed, or, for a timer, when it fires.
func formatChan(b *strings.Builder, ch *ChanObj) {
	if ch.Timer != nil {
		t := ch.Timer
		switch {
		case t.Period > 0 && t.When.IsZero():
			b.WriteString("ticker(stopped)")
		case t.Period > 0:
			b.WriteString("ticker(every " + t.Period.String() + ", next " + FormatTime(t.When) + ")")
		case t.When.IsZero():
			b.WriteString("timer(stopped)")
		default:
			b.WriteString("timer(at " + FormatTime(t.When) + ")")
		}
		return
	}
	b.WriteString("chan[")
	for i, v := range ch.Buf {
		if i > 0 {
			b.WriteString(", ")
		}
		format(b, v)
	}
	b.WriteString("] (cap " + strconv.Itoa(ch.Cap))
	if ch.Closed {
		b.WriteString(", closed")
	}
	b.WriteString(")")
}

// Blocked says what a task in a channel statement waits for, for the trace.
func (in *Interp) Blocked(t *Task) string {
	op := t.Op
	if op == nil {
		return ""
	}
	if op.What != "" {
		if op.Chosen >= 0 {
			return "ready to go on after its " + op.What
		}
		return "blocked in " + op.What
	}
	what := "receive"
	switch op.Node.(type) {
	case *ast.SelectStmt:
		what = "select"
	case *ast.SendStmt:
		what = "send"
	}
	if op.Chosen >= 0 {
		return "ready to go on after its " + what
	}
	if what == "select" {
		return "blocked in select"
	}
	return "blocked in a " + what
}

// argLabel prints an argument of a goroutine for its name, which does not
// change as the goroutine runs: a channel or a timer is named, not shown.
func argLabel(v Value) string {
	switch v := v.(type) {
	case *ChanObj:
		if v != nil {
			return "chan"
		}
	case TimerVal:
		if v.Ch != nil {
			return "timer"
		}
	case SyncPtr:
		switch v.Obj.(type) {
		case *MutexObj:
			return "&mutex"
		case *RWMutexObj:
			return "&rwmutex"
		case *WaitGroupObj:
			return "&waitgroup"
		}
	}
	return Format(v)
}
