// Package interp runs a Go model: it evaluates the subset of Go a model
// uses, one step at a time, on explicit, copyable states.
package interp

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"math"
	"strconv"

	"github.com/hunghg255/tla-go/internal/model"
	"time"
)

// Options bound the values the checker tries.
type Options struct {
	IntMin, IntMax int64    // ints tried for an int parameter (default -3..3)
	Strings        []string // strings tried (default "", "a", "b")
	MaxLen         int      // longest slice or map tried (default 2)
	StepLimit      int      // statements one call may run (default 1,000,000)

	// The logical clock, for models that use package time: each "time
	// passes" step moves it ClockStep (default 1s), at most MaxClockSteps
	// times in a behavior (0 means the default, 3; below 0, never).
	ClockStep     time.Duration
	MaxClockSteps int
}

// Interp evaluates a model.
type Interp struct {
	m        *model.Model
	opts     Options
	globals  []Value
	old      []Value  // the state before the step, for tla.Old
	same     identity // which objects of old are which of globals, in a rule about a step
	steps    int
	free     map[*ast.FuncLit][]string // freeVars, worked out once per literal
	clock    int                       // the clock of the state being run
	oldClock int                       // and of the state before the step, for tla.Old

	cur     *State // the state a step is building: goroutines and blocked calls live in it
	running *Task  // the call the step runs, which a go statement's goroutine takes its fairness from

	once map[*ast.CallExpr]Value // set while x op= y evaluates x (see update)

	// the choices of the step being run (see choose)
	choices   []int
	choicePos int
	arity     []int
	fixed     bool
}

// New makes an interpreter for a model.
func New(m *model.Model, opts Options) *Interp {
	if opts.IntMin == 0 && opts.IntMax == 0 {
		opts.IntMin, opts.IntMax = -3, 3
	}
	if opts.Strings == nil {
		opts.Strings = []string{"", "a", "b"}
	}
	if opts.MaxLen == 0 {
		opts.MaxLen = 2
	}
	if opts.StepLimit == 0 {
		opts.StepLimit = 1_000_000
	}
	if opts.ClockStep <= 0 {
		opts.ClockStep = time.Second
	}
	switch {
	case opts.MaxClockSteps == 0:
		opts.MaxClockSteps = 3
	case opts.MaxClockSteps < 0:
		opts.MaxClockSteps = 0
	}
	return &Interp{m: m, opts: opts, free: map[*ast.FuncLit][]string{}}
}

// Model returns the model the interpreter runs.
func (in *Interp) Model() *model.Model { return in.m }

// ---- errors ----

// RuntimeError is an error Go itself would raise (index out of range, nil
// map write, division by zero...). It is a bug in the model's code.
type RuntimeError struct{ Pos, Msg string }

func (e *RuntimeError) Error() string { return e.Pos + ": " + e.Msg }

// Refusal is a panic the model raised itself, or a false tla.Assume. The
// call is refused, as if it never happened.
type Refusal struct {
	Pos, Msg  string
	Value     Value // what was passed to panic; nil for tla.Assume
	Goroutine bool  // the panic is in a goroutine: it crashes the program, as in Go
}

func (e *Refusal) Error() string { return e.Pos + ": panic: " + e.Msg }

// Unsupported means the model uses Go that tla-go cannot run yet.
type Unsupported struct{ Pos, Msg string }

func (e *Unsupported) Error() string { return e.Pos + ": not supported: " + e.Msg }

func (in *Interp) runtimeErr(n ast.Node, format string, args ...any) {
	panic(&RuntimeError{in.m.Pos(n.Pos()), fmt.Sprintf(format, args...)})
}

func (in *Interp) unsupported(n ast.Node, format string, args ...any) {
	panic(&Unsupported{in.m.Pos(n.Pos()), fmt.Sprintf(format, args...)})
}

// catch turns the interpreter's panics back into errors.
func catch(err *error) {
	if r := recover(); r != nil {
		switch e := r.(type) {
		case *RuntimeError:
			*err = e
		case *Refusal:
			*err = e
		case *Unsupported:
			*err = e
		case *ChoiceNeeded:
			*err = e
		default:
			panic(r)
		}
	}
}

func (in *Interp) tick(n ast.Node) {
	in.steps++
	if in.steps > in.opts.StepLimit {
		in.runtimeErr(n, "the call did not finish after %d statements; is there an endless loop?", in.opts.StepLimit)
	}
}

// ---- types ----

// typed gives an untyped nil the type it is stored as: a nil slice, map,
// pointer or function is that type's zero value, so it behaves, prints and
// counts as one state the same way however it was made.
func (in *Interp) typed(v Value, t types.Type, at ast.Node) Value {
	if _, ok := v.(Nil); !ok || t == nil {
		return v
	}
	switch t.Underlying().(type) {
	case *types.Slice, *types.Map, *types.Pointer, *types.Chan:
		return in.Zero(t, at)
	}
	return v
}

func (in *Interp) typeOf(e ast.Expr) types.Type {
	if tv, ok := in.m.Info.Types[e]; ok {
		return tv.Type
	}
	if id, ok := e.(*ast.Ident); ok {
		if obj := in.m.Info.ObjectOf(id); obj != nil {
			return obj.Type()
		}
	}
	return nil
}

// Zero returns the zero value of a type.
func (in *Interp) Zero(t types.Type, at ast.Node) Value {
	if model.IsMutex(t) {
		return &MutexObj{}
	}
	if syncName(t) == "WaitGroup" {
		return &WaitGroupObj{}
	}
	if syncName(t) == "RWMutex" {
		return &RWMutexObj{W: &MutexObj{}}
	}
	if isSyncPtr(t) {
		return SyncPtr{}
	}
	if model.IsTime(t) {
		return TimeVal{}
	}
	if isTimerPtr(t) {
		return TimerVal{}
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsBoolean != 0:
			return false
		case u.Info()&types.IsString != 0:
			return ""
		case u.Info()&types.IsFloat != 0:
			return float64(0)
		case u.Info()&types.IsInteger != 0:
			return int64(0)
		case u.Kind() == types.UntypedNil:
			return Nil{}
		}
	case *types.Struct:
		sv := &StructVal{Type: t, Fields: make([]Value, u.NumFields())}
		for i := range sv.Fields {
			sv.Fields[i] = in.Zero(u.Field(i).Type(), at)
		}
		return sv
	case *types.Array:
		av := &ArrayVal{Elems: make([]Value, u.Len())}
		for i := range av.Elems {
			av.Elems[i] = in.Zero(u.Elem(), at)
		}
		return av
	case *types.Slice:
		return SliceVal{}
	case *types.Map:
		return (*MapObj)(nil)
	case *types.Chan:
		return (*ChanObj)(nil)
	case *types.Pointer:
		return PtrVal{}
	case *types.Interface, *types.Signature:
		return Nil{}
	}
	in.unsupported(at, "values of type %s", t)
	return nil
}

func basicInfo(t types.Type) types.BasicInfo {
	if t == nil {
		return 0
	}
	if b, ok := t.Underlying().(*types.Basic); ok {
		return b.Info()
	}
	return 0
}

func isUnsigned(t types.Type) bool { return basicInfo(t)&types.IsUnsigned != 0 }

// wrap makes an int result overflow as the Go type does.
func wrap(v int64, t types.Type) Value {
	b, ok := t.Underlying().(*types.Basic)
	if !ok {
		return v
	}
	switch b.Kind() {
	case types.Int8:
		return int64(int8(v))
	case types.Int16:
		return int64(int16(v))
	case types.Int32:
		return int64(int32(v))
	case types.Uint8:
		return int64(uint8(v))
	case types.Uint16:
		return int64(uint16(v))
	case types.Uint32:
		return int64(uint32(v))
	case types.Uint, types.Uint64, types.Uintptr:
		return uintValue(uint64(v))
	}
	return v
}

// roundFloat makes a float result as precise as its Go type.
func roundFloat(v float64, t types.Type) float64 {
	if b, ok := t.Underlying().(*types.Basic); ok && b.Kind() == types.Float32 {
		return float64(float32(v))
	}
	return v
}

func (in *Interp) constValue(tv types.TypeAndValue) Value {
	v := tv.Value
	info := basicInfo(tv.Type)
	switch v.Kind() {
	case constant.Bool:
		return constant.BoolVal(v)
	case constant.String:
		return constant.StringVal(v)
	case constant.Int:
		if info&types.IsFloat != 0 {
			f, _ := constant.Float64Val(v)
			return roundFloat(f, tv.Type)
		}
		if i, ok := constant.Int64Val(v); ok {
			return i
		}
		u, _ := constant.Uint64Val(v)
		return uintValue(u)
	case constant.Float:
		if info&types.IsInteger != 0 {
			if i, ok := constant.Int64Val(constant.ToInt(v)); ok {
				return i
			}
			u, _ := constant.Uint64Val(constant.ToInt(v))
			return uintValue(u)
		}
		f, _ := constant.Float64Val(v)
		return roundFloat(f, tv.Type)
	}
	return Nil{}
}

// ---- expressions ----

func (in *Interp) evalBool(e ast.Expr, sc *Scope) bool {
	b, ok := in.eval(e, sc).(bool)
	if !ok {
		in.unsupported(e, "expected a bool")
	}
	return b
}

func (in *Interp) evalInt(e ast.Expr, sc *Scope) int64 {
	switch v := in.eval(e, sc).(type) {
	case int64:
		return v
	case uint64:
		return math.MaxInt64 // beyond any length or index, as it is
	case float64:
		return int64(v)
	}
	in.unsupported(e, "expected an integer")
	return 0
}

// eval evaluates an expression to one value. Struct and array values are
// returned as stored, not copied: whoever stores them copies them.
func (in *Interp) eval(e ast.Expr, sc *Scope) Value {
	v := in.evalMulti(e, sc)
	if t, ok := v.(Tuple); ok {
		if len(t) == 0 {
			in.unsupported(e, "a call without results used as a value")
		}
		return t[0]
	}
	return v
}

func (in *Interp) evalMulti(e ast.Expr, sc *Scope) Value {
	if tv, ok := in.m.Info.Types[e]; ok && tv.Value != nil {
		return in.constValue(tv)
	}
	switch e := e.(type) {
	case *ast.ParenExpr:
		return in.evalMulti(e.X, sc)
	case *ast.Ident:
		return in.evalIdent(e, sc)
	case *ast.BasicLit:
		return in.constValue(in.m.Info.Types[e])
	case *ast.CompositeLit:
		return in.compositeLit(e, in.typeOf(e), sc)
	case *ast.UnaryExpr:
		return in.unary(e, sc)
	case *ast.BinaryExpr:
		return in.binary(e, sc)
	case *ast.CallExpr:
		if in.once != nil {
			return in.onceCall(e, sc)
		}
		return in.call(e, sc)
	case *ast.FuncLit:
		return in.closure(e, sc)
	case *ast.SelectorExpr:
		return in.selector(e, sc)
	case *ast.IndexExpr:
		return in.index(e, sc, false)
	case *ast.SliceExpr:
		return in.slice(e, sc)
	case *ast.StarExpr:
		v := in.eval(e.X, sc)
		if p, ok := v.(SyncPtr); ok {
			if p.Obj == nil {
				in.runtimeErr(e, "invalid memory address or nil pointer dereference")
			}
			return p.Obj
		}
		p, ok := v.(PtrVal)
		if !ok {
			in.unsupported(e, "dereferencing this pointer")
		}
		if p.Target == nil {
			in.runtimeErr(e, "invalid memory address or nil pointer dereference")
		}
		return p.Target
	case *ast.TypeAssertExpr:
		in.unsupported(e, "type assertions")
	}
	in.unsupported(e, "the expression %T", e)
	return nil
}

func (in *Interp) evalIdent(id *ast.Ident, sc *Scope) Value {
	obj := in.m.Info.Uses[id]
	if obj == nil {
		obj = in.m.Info.Defs[id]
	}
	switch o := obj.(type) {
	case *types.Var:
		if idx, ok := in.m.VarIndex[o]; ok {
			return in.globals[idx]
		}
		if s, i := sc.lookup(id.Name); s != nil {
			return s.Vals[i]
		}
		in.unsupported(id, "the variable %s is not in scope here", id.Name)
	case *types.Nil:
		// The type checker records the type nil takes from its context:
		// a nil slice, map or pointer is that type's zero value.
		if tv, ok := in.m.Info.Types[id]; ok && tv.Type != nil {
			if b, ok := tv.Type.(*types.Basic); !ok || b.Kind() != types.UntypedNil {
				return in.Zero(tv.Type, id)
			}
		}
		return Nil{}
	case *types.Const:
		return in.constValue(types.TypeAndValue{Type: o.Type(), Value: o.Val()})
	case *types.Func:
		if decl := in.m.Funcs[o]; decl != nil && decl.Body != nil {
			if o.Type().(*types.Signature).TypeParams() != nil {
				in.unsupported(id, "a generic function used as a value")
			}
			return &FuncVal{Decl: decl}
		}
	}
	in.unsupported(id, "the name %s used as a value", id.Name)
	return nil
}

func (in *Interp) unary(e *ast.UnaryExpr, sc *Scope) Value {
	if e.Op == token.AND {
		x := ast.Unparen(e.X)
		if lit, ok := x.(*ast.CompositeLit); ok {
			v := in.eval(lit, sc)
			if isSyncObj(v) {
				return SyncPtr{Obj: v}
			}
			sv, ok := v.(*StructVal)
			if !ok {
				in.unsupported(e, "pointers to values other than structs")
			}
			return PtrVal{Target: sv}
		}
		v := in.eval(x, sc)
		if isSyncObj(v) {
			return SyncPtr{Obj: v} // &mu, &wg
		}
		sv, ok := v.(*StructVal)
		if !ok {
			in.unsupported(e, "pointers to values other than structs")
		}
		return PtrVal{Target: sv}
	}
	if e.Op == token.ARROW {
		in.unsupported(e, "a receive inside an expression; receive in a statement of its own (v := <-ch, v, ok := <-ch) or a select case")
	}
	v := in.eval(e.X, sc)
	t := in.typeOf(e)
	if u, ok := v.(uint64); ok && e.Op != token.ADD {
		v = int64(u) // the same bits
	}
	switch e.Op {
	case token.NOT:
		return !v.(bool)
	case token.SUB:
		switch v := v.(type) {
		case int64:
			return wrap(-v, t)
		case float64:
			return -v
		}
	case token.ADD:
		return v
	case token.XOR:
		if i, ok := v.(int64); ok {
			return wrap(^i, t)
		}
	}
	in.unsupported(e, "the operator %s", e.Op)
	return nil
}

func (in *Interp) binary(e *ast.BinaryExpr, sc *Scope) Value {
	switch e.Op {
	case token.LAND:
		return in.evalBool(e.X, sc) && in.evalBool(e.Y, sc)
	case token.LOR:
		return in.evalBool(e.X, sc) || in.evalBool(e.Y, sc)
	}
	x := in.eval(e.X, sc)
	y := in.eval(e.Y, sc)
	xt, yt := in.typeOf(e.X), in.typeOf(e.Y)
	if (e.Op == token.EQL || e.Op == token.NEQ) && (holdsInterface(xt) || holdsInterface(yt)) {
		// tla-go does not keep the type of the value an interface holds
		_, xNil := x.(Nil)
		_, yNil := y.(Nil)
		if !xNil && !yNil || isNilValue(x) != xNil || isNilValue(y) != yNil {
			in.unsupported(e, "comparing interface values other than errors")
		}
	}
	return in.binop(e, e.Op, x, y, xt, in.typeOf(e))
}

// binop applies op to two values; xt is the operands' type and rt the result's.
func (in *Interp) binop(at ast.Node, op token.Token, x, y Value, xt, rt types.Type) Value {
	if (op == token.EQL || op == token.NEQ) && xt != nil && holdsSync(xt) {
		in.unsupported(at, "comparing values that hold a sync.Mutex, RWMutex or WaitGroup")
	}
	switch op {
	case token.EQL:
		return in.same.equal(x, y)
	case token.NEQ:
		return !in.same.equal(x, y)
	}
	if _, big := y.(uint64); big && (op == token.SHL || op == token.SHR) {
		y = int64(math.MaxInt64) // a shift count that shifts everything out
	}
	if u, ok := x.(uint64); ok {
		x = int64(u)
	}
	switch xv := x.(type) {
	case int64:
		yv, ok := intBits(y)
		if !ok {
			break
		}
		unsigned := isUnsigned(xt)
		switch op {
		case token.ADD:
			return wrap(xv+yv, rt)
		case token.SUB:
			return wrap(xv-yv, rt)
		case token.MUL:
			return wrap(xv*yv, rt)
		case token.QUO:
			if yv == 0 {
				in.runtimeErr(at, "integer divide by zero")
			}
			if unsigned {
				return wrap(int64(uint64(xv)/uint64(yv)), rt)
			}
			return wrap(xv/yv, rt)
		case token.REM:
			if yv == 0 {
				in.runtimeErr(at, "integer divide by zero")
			}
			if unsigned {
				return wrap(int64(uint64(xv)%uint64(yv)), rt)
			}
			return wrap(xv%yv, rt)
		case token.AND:
			return wrap(xv&yv, rt)
		case token.OR:
			return wrap(xv|yv, rt)
		case token.XOR:
			return wrap(xv^yv, rt)
		case token.AND_NOT:
			return wrap(xv&^yv, rt)
		case token.SHL:
			if yv < 0 {
				in.runtimeErr(at, "negative shift amount")
			}
			return wrap(xv<<uint64(yv), rt)
		case token.SHR:
			if yv < 0 {
				in.runtimeErr(at, "negative shift amount")
			}
			if unsigned {
				return uintValue(uint64(xv) >> uint64(yv))
			}
			return xv >> uint64(yv)
		case token.LSS, token.LEQ, token.GTR, token.GEQ:
			c := 0
			if unsigned {
				switch {
				case uint64(xv) < uint64(yv):
					c = -1
				case uint64(xv) > uint64(yv):
					c = 1
				}
			} else {
				c = compareValues(xv, yv)
			}
			return compareResult(op, c)
		}
	case float64:
		yv, ok := y.(float64)
		if !ok {
			break
		}
		switch op {
		case token.ADD:
			return roundFloat(xv+yv, rt)
		case token.SUB:
			return roundFloat(xv-yv, rt)
		case token.MUL:
			return roundFloat(xv*yv, rt)
		case token.QUO:
			return roundFloat(xv/yv, rt)
		case token.LSS:
			return xv < yv
		case token.LEQ:
			return xv <= yv
		case token.GTR:
			return xv > yv
		case token.GEQ:
			return xv >= yv
		}
	case string:
		yv, ok := y.(string)
		if !ok {
			break
		}
		switch op {
		case token.ADD:
			return xv + yv
		case token.LSS, token.LEQ, token.GTR, token.GEQ:
			return compareResult(op, compareValues(xv, yv))
		}
	}
	in.unsupported(at, "the operator %s on %s and %s", op, Format(x), Format(y))
	return nil
}

func compareResult(op token.Token, c int) bool {
	switch op {
	case token.LSS:
		return c < 0
	case token.LEQ:
		return c <= 0
	case token.GTR:
		return c > 0
	}
	return c >= 0
}

func (in *Interp) compositeLit(e *ast.CompositeLit, t types.Type, sc *Scope) Value {
	if p, ok := t.Underlying().(*types.Pointer); ok { // &T elided in []*T{{...}}
		v := in.compositeLit(e, p.Elem(), sc)
		if isSyncObj(v) {
			return SyncPtr{Obj: v}
		}
		sv, ok := v.(*StructVal)
		if !ok {
			in.unsupported(e, "pointers to values other than structs")
		}
		return PtrVal{Target: sv}
	}
	elemValue := func(x ast.Expr, et types.Type) Value {
		if lit, ok := x.(*ast.CompositeLit); ok && lit.Type == nil {
			return in.compositeLit(lit, et, sc)
		}
		return in.typed(copyValue(in.eval(x, sc)), et, x)
	}
	if syncName(t) != "" {
		return in.Zero(t, e) // sync.Mutex{}, sync.WaitGroup{}: a fresh zero
	}
	switch u := t.Underlying().(type) {
	case *types.Struct:
		sv := in.Zero(t, e).(*StructVal)
		for i, elt := range e.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				name := kv.Key.(*ast.Ident).Name
				for j := 0; j < u.NumFields(); j++ {
					if u.Field(j).Name() == name {
						sv.Fields[j] = elemValue(kv.Value, u.Field(j).Type())
					}
				}
				continue
			}
			sv.Fields[i] = elemValue(elt, u.Field(i).Type())
		}
		return sv
	case *types.Slice, *types.Array:
		var et types.Type
		n := 0
		if s, ok := u.(*types.Slice); ok {
			et = s.Elem()
		} else {
			et = u.(*types.Array).Elem()
			n = int(u.(*types.Array).Len())
		}
		var elems []Value
		set := func(i int, v Value) {
			for len(elems) <= i {
				elems = append(elems, in.Zero(et, e))
			}
			elems[i] = v
		}
		next := 0
		for _, elt := range e.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				next = int(in.evalInt(kv.Key, sc))
				set(next, elemValue(kv.Value, et))
			} else {
				set(next, elemValue(elt, et))
			}
			next++
		}
		if _, ok := u.(*types.Array); ok {
			for len(elems) < n {
				elems = append(elems, in.Zero(et, e))
			}
			return &ArrayVal{Elems: elems}
		}
		if elems == nil {
			elems = []Value{}
		}
		return SliceVal{Arr: &ArrayObj{Elems: elems}, Len: len(elems), Cap: len(elems)}
	case *types.Map:
		in.checkMapKey(u.Key(), e)
		m := newMap()
		for _, elt := range e.Elts {
			kv := elt.(*ast.KeyValueExpr)
			k := elemValue(kv.Key, u.Key())
			in.checkNaNKey(k, kv.Key)
			v := elemValue(kv.Value, u.Elem())
			if entry := in.same.find(m, k); entry != nil {
				entry.Val = v // one key twice, by way of two pointers
			} else {
				m.put(k, v)
			}
		}
		return m
	}
	in.unsupported(e, "composite literals of type %s", t)
	return nil
}

func (in *Interp) selector(e *ast.SelectorExpr, sc *Scope) Value {
	if sel, ok := in.m.Info.Selections[e]; ok && sel.Kind() == types.FieldVal {
		v := in.eval(e.X, sc)
		for _, idx := range sel.Index() {
			v = in.field(e, v, idx)
		}
		return v
	}
	if id, ok := e.X.(*ast.Ident); ok {
		if _, ok := in.m.Info.Uses[id].(*types.PkgName); ok {
			in.unsupported(e, "%s.%s used as a value (library functions can only be called)", id.Name, e.Sel.Name)
		}
	}
	if sel, ok := in.m.Info.Selections[e]; ok && sel.Kind() == types.MethodVal {
		if decl := in.m.Funcs[sel.Obj().(*types.Func)]; decl != nil && decl.Body != nil {
			return &FuncVal{Decl: decl, Recv: in.receiver(e, e, sel, sc)}
		}
	}
	in.unsupported(e, "this method used as a value")
	return nil
}

func (in *Interp) field(at ast.Node, v Value, idx int) Value {
	if tv, ok := v.(TimerVal); ok && idx == 0 { // t.C
		if tv.Ch == nil {
			in.runtimeErr(at, "invalid memory address or nil pointer dereference")
		}
		return tv.Ch
	}
	if p, ok := v.(PtrVal); ok {
		if p.Target == nil {
			in.runtimeErr(at, "invalid memory address or nil pointer dereference")
		}
		v = p.Target
	}
	sv, ok := v.(*StructVal)
	if !ok {
		in.unsupported(at, "a field of %s", Format(v))
	}
	return sv.Fields[idx]
}

func (in *Interp) index(e *ast.IndexExpr, sc *Scope, commaOK bool) Value {
	x := in.eval(e.X, sc)
	switch xv := x.(type) {
	case *MapObj:
		k := in.eval(e.Index, sc)
		var entry *MapEntry
		if xv != nil {
			entry = in.same.find(xv, k)
		}
		var v Value
		if entry != nil {
			v = entry.Val
		} else {
			v = in.Zero(in.typeOf(e.X).Underlying().(*types.Map).Elem(), e) // e itself is a tuple in v, ok := m[k]
		}
		if commaOK {
			return Tuple{v, entry != nil}
		}
		return v
	case PtrVal:
		in.unsupported(e, "indexing through a pointer")
	}
	i := in.evalInt(e.Index, sc)
	switch xv := x.(type) {
	case SliceVal:
		if i < 0 || i >= int64(xv.Len) {
			in.runtimeErr(e, "index out of range [%d] with length %d", i, xv.Len)
		}
		return xv.Arr.Elems[xv.Off+int(i)]
	case *ArrayVal:
		if i < 0 || i >= int64(len(xv.Elems)) {
			in.runtimeErr(e, "index out of range [%d] with length %d", i, len(xv.Elems))
		}
		return xv.Elems[i]
	case string:
		if i < 0 || i >= int64(len(xv)) {
			in.runtimeErr(e, "index out of range [%d] with length %d", i, len(xv))
		}
		return int64(xv[i])
	}
	in.unsupported(e, "indexing %s", Format(x))
	return nil
}

func (in *Interp) slice(e *ast.SliceExpr, sc *Scope) Value {
	x := in.eval(e.X, sc)
	bound := func(b ast.Expr, def int) int {
		if b == nil {
			return def
		}
		return int(in.evalInt(b, sc))
	}
	switch xv := x.(type) {
	case string:
		lo, hi := bound(e.Low, 0), bound(e.High, len(xv))
		if lo < 0 || hi > len(xv) || lo > hi {
			in.runtimeErr(e, "slice bounds out of range [%d:%d] with length %d", lo, hi, len(xv))
		}
		return xv[lo:hi]
	case SliceVal:
		lo, hi, max := bound(e.Low, 0), bound(e.High, xv.Len), bound(e.Max, xv.Cap)
		if lo < 0 || hi < lo || max < hi || max > xv.Cap {
			in.runtimeErr(e, "slice bounds out of range [%d:%d:%d] with capacity %d", lo, hi, max, xv.Cap)
		}
		if xv.Arr == nil {
			return xv
		}
		return SliceVal{Arr: xv.Arr, Off: xv.Off + lo, Len: hi - lo, Cap: max - lo}
	case *ArrayVal:
		lo, hi := bound(e.Low, 0), bound(e.High, len(xv.Elems))
		if lo < 0 || hi < lo || hi > len(xv.Elems) {
			in.runtimeErr(e, "slice bounds out of range [%d:%d] with length %d", lo, hi, len(xv.Elems))
		}
		in.unsupported(e, "slicing an array (it would share the array's storage)")
	}
	in.unsupported(e, "slicing %s", Format(x))
	return nil
}

// ---- storing ----

// setSlot stores v in a variable, element or field. A struct or array is
// copied into the existing storage, so pointers to it see the new value.
func (in *Interp) setSlot(at ast.Node, slot *Value, v Value) {
	in.moveInto(at, slot, copyValue(v))
}

// moveInto stores v, which nothing else holds, in a slot.
func (in *Interp) moveInto(at ast.Node, slot *Value, v Value) {
	switch old := (*slot).(type) {
	case *StructVal:
		if nv, ok := v.(*StructVal); ok {
			for i := range old.Fields {
				in.moveInto(at, &old.Fields[i], nv.Fields[i])
			}
			return
		}
	case *ArrayVal:
		if nv, ok := v.(*ArrayVal); ok {
			for i := range old.Elems {
				in.moveInto(at, &old.Elems[i], nv.Elems[i])
			}
			return
		}
	case *MutexObj, *RWMutexObj, *WaitGroupObj:
		in.overwriteSync(at, old, v)
		return
	}
	*slot = v
}

// store assigns v to the place e names.
func (in *Interp) store(e ast.Expr, sc *Scope, v Value) {
	in.place(e, sc)(v)
}

// place evaluates the operands of an assignment's left side (indexes and
// pointers) and returns the store into the place they name. Go evaluates
// them, and the right side, before it assigns anything.
func (in *Interp) place(e ast.Expr, sc *Scope) func(Value) {
	set := in.placeOf(e, sc)
	return func(v Value) { set(in.typed(v, in.typeOf(e), e)) }
}

func (in *Interp) placeOf(e ast.Expr, sc *Scope) func(Value) {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return in.placeOf(e.X, sc)
	case *ast.Ident:
		if e.Name == "_" {
			return func(Value) {}
		}
		if gv, ok := in.m.Info.ObjectOf(e).(*types.Var); ok {
			if idx, ok := in.m.VarIndex[gv]; ok {
				return func(v Value) { in.setSlot(e, &in.globals[idx], v) }
			}
		}
		s, i := sc.lookup(e.Name)
		if s == nil {
			in.unsupported(e, "assigning to %s", e.Name)
		}
		return func(v Value) { in.setSlot(e, &s.Vals[i], v) }
	case *ast.IndexExpr:
		switch xv := in.eval(e.X, sc).(type) {
		case *MapObj:
			k := copyValue(in.eval(e.Index, sc))
			return func(v Value) {
				if xv == nil {
					in.runtimeErr(e, "assignment to entry in nil map")
				}
				in.checkNaNKey(k, e.Index)
				if entry := in.same.find(xv, k); entry != nil {
					in.setSlot(e, &entry.Val, v)
				} else {
					xv.put(k, copyValue(v))
				}
			}
		case SliceVal:
			i := in.evalInt(e.Index, sc)
			return func(v Value) {
				if i < 0 || i >= int64(xv.Len) {
					in.runtimeErr(e, "index out of range [%d] with length %d", i, xv.Len)
				}
				in.setSlot(e, &xv.Arr.Elems[xv.Off+int(i)], v)
			}
		case *ArrayVal:
			i := in.evalInt(e.Index, sc)
			return func(v Value) {
				if i < 0 || i >= int64(len(xv.Elems)) {
					in.runtimeErr(e, "index out of range [%d] with length %d", i, len(xv.Elems))
				}
				in.setSlot(e, &xv.Elems[i], v)
			}
		default:
			in.unsupported(e, "assigning into %s", Format(xv))
		}
	case *ast.SelectorExpr:
		sel, ok := in.m.Info.Selections[e]
		if !ok || sel.Kind() != types.FieldVal {
			in.unsupported(e, "assigning to %s", e.Sel.Name)
		}
		v0 := in.eval(e.X, sc)
		path := sel.Index()
		for _, idx := range path[:len(path)-1] {
			v0 = in.field(e, v0, idx)
		}
		return func(v Value) {
			if p, ok := v0.(PtrVal); ok {
				if p.Target == nil {
					in.runtimeErr(e, "invalid memory address or nil pointer dereference")
				}
				v0 = p.Target
			}
			sv, ok := v0.(*StructVal)
			if !ok {
				in.unsupported(e, "assigning a field of %s", Format(v0))
			}
			in.setSlot(e, &sv.Fields[path[len(path)-1]], v)
		}
	case *ast.StarExpr:
		x := in.eval(e.X, sc)
		return func(v Value) {
			if isNilValue(x) {
				in.runtimeErr(e, "invalid memory address or nil pointer dereference")
			}
			var slot Value
			switch p := x.(type) {
			case SyncPtr:
				slot = p.Obj
			case PtrVal:
				slot = p.Target
			default:
				in.unsupported(e, "assigning through this pointer")
			}
			in.setSlot(e, &slot, v)
		}
	}
	in.unsupported(e, "assigning to %T", e)
	return nil
}

// update runs x op= y and x++: x's operands are evaluated once.
func (in *Interp) update(s ast.Node, x ast.Expr, sc *Scope, op token.Token, y func(cur Value) Value) {
	outer := in.once
	in.once = map[*ast.CallExpr]Value{}
	set := in.place(x, sc)
	cur := in.eval(x, sc)
	in.once = outer
	set(in.binop(s, op, cur, y(cur), in.typeOf(x), in.typeOf(x)))
}

// onceCall evaluates a call in the left side of x op= y, which is read and
// then assigned, only the first time.
func (in *Interp) onceCall(e *ast.CallExpr, sc *Scope) Value {
	once := in.once
	if v, ok := once[e]; ok {
		return v
	}
	in.once = nil // the calls the callee makes are its own
	v := in.call(e, sc)
	in.once = once
	once[e] = v
	return v
}

func itoa(i int) string { return strconv.Itoa(i) }

// isTimerPtr reports whether t is *time.Timer or *time.Ticker.
func isTimerPtr(t types.Type) bool {
	p, ok := t.(*types.Pointer)
	if !ok {
		return false
	}
	named, ok := p.Elem().(*types.Named)
	if !ok || named.Obj().Pkg() == nil || named.Obj().Pkg().Path() != "time" {
		return false
	}
	return named.Obj().Name() == "Timer" || named.Obj().Name() == "Ticker"
}

// checkMapKey refuses map keys keyString cannot tell apart as Go does.
func (in *Interp) checkMapKey(key types.Type, at ast.Node) {
	if holdsInterface(key) {
		in.unsupported(at, "map keys that are or hold an interface other than error")
	}
	if isTimePkgTime(key) {
		return
	}
	if _, ok := key.Underlying().(*types.Chan); ok || isTimerPtr(key) {
		in.unsupported(at, "channels and timers as map keys")
	}
	if isSyncPtr(key) || holdsSync(key) {
		in.unsupported(at, "map keys that hold or point to a sync.Mutex, RWMutex or WaitGroup")
	}
	switch u := key.Underlying().(type) {
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			in.checkMapKey(u.Field(i).Type(), at)
		}
	case *types.Array:
		in.checkMapKey(u.Elem(), at)
	}
}

// checkNaNKey refuses to add a NaN to a map: it equals no key, itself
// included, so each one Go adds is a new entry that no lookup finds.
func (in *Interp) checkNaNKey(k Value, at ast.Node) {
	if holdsNaN(k) {
		in.unsupported(at, "NaN as a map key")
	}
}

func isErrorType(t types.Type) bool {
	return types.Identical(t.Underlying(), types.Universe.Lookup("error").Type().Underlying())
}

func isTimePkgTime(t types.Type) bool {
	n, ok := t.(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "time" && n.Obj().Name() == "Time"
}

// holdsInterface reports whether a value of type t is, or has inside it, an
// interface other than error.
func holdsInterface(t types.Type) bool {
	if t == nil || t == types.Typ[types.UntypedNil] || isErrorType(t) || isTimePkgTime(t) {
		return false
	}
	switch u := t.Underlying().(type) {
	case *types.Interface:
		return true
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if holdsInterface(u.Field(i).Type()) {
				return true
			}
		}
	case *types.Array:
		return holdsInterface(u.Elem())
	}
	return false
}
