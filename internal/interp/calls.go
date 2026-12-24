package interp

import (
	"errors"
	"go/ast"
	"go/types"
	"math"
	"math/bits"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/hunghg255/tla-go/internal/model"
)

type callKind uint8

const (
	callUser callKind = iota
	callMutexLock
	callMutexUnlock
	callMutexTryLock
	callErrorMethod
	callLib
	callBuiltin
	callLit
)

// callable is a resolved function: what a call or a defer will run.
type callable struct {
	kind callKind
	decl *ast.FuncDecl
	recv Value
	name string       // library or builtin name
	lit  *ast.FuncLit // a function literal and its captured variables
	env  *Scope
}

// resolve finds what a call expression calls, evaluating its receiver.
func (in *Interp) resolve(call *ast.CallExpr, sc *Scope) *callable {
	fun := ast.Unparen(call.Fun)
	if ix, ok := fun.(*ast.IndexExpr); ok && in.isFuncName(ix.X) { // explicit instantiation f[int](x)
		fun = ix.X
	}
	if ix, ok := fun.(*ast.IndexListExpr); ok {
		fun = ix.X
	}
	switch f := fun.(type) {
	case *ast.Ident:
		switch obj := in.m.Info.Uses[f].(type) {
		case *types.Builtin:
			return &callable{kind: callBuiltin, name: obj.Name()}
		case *types.Func:
			if decl := in.m.FuncDecl(obj, in.m.Info.Instances[f].TypeArgs); decl != nil {
				return &callable{kind: callUser, decl: decl}
			}
		case *types.Var:
			return in.funcCallable(call, in.eval(f, sc))
		}
		in.unsupported(call, "calling %s (only functions declared in the model can be called)", f.Name)
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok {
			if pkg, ok := in.m.Info.Uses[id].(*types.PkgName); ok {
				path := pkg.Imported().Path()
				if path == model.TlaPath {
					return &callable{kind: callLib, name: "tla." + f.Sel.Name}
				}
				return &callable{kind: callLib, name: path + "." + f.Sel.Name}
			}
		}
		sel := in.m.Selections[f]
		if sel != nil && sel.Kind() == types.FieldVal {
			return in.funcCallable(call, in.eval(f, sc))
		}
		if sel == nil || sel.Kind() != types.MethodVal {
			in.unsupported(call, "calling %s", f.Sel.Name)
		}
		if name := syncMethod(sel); name != "" {
			return in.syncCall(call, name, f.Sel.Name, in.syncObj(call, f, sel, sc))
		}
		method := sel.Obj().(*types.Func)
		if isInterface(recvType(method)) {
			return in.dispatch(call, in.embedded(call, f, sel, sc), method)
		}
		return in.method(call, method, in.receiver(call, f, sel, sc))
	}
	return in.funcCallable(call, in.eval(fun, sc))
}

// isFuncName reports whether e names a declared function, as in f[int].
func (in *Interp) isFuncName(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Ident:
		_, ok := in.m.Info.Uses[e].(*types.Func)
		return ok
	case *ast.SelectorExpr:
		_, ok := in.m.Info.Uses[e.Sel].(*types.Func)
		return ok && in.m.Selections[e] == nil
	}
	return false
}

// receiver evaluates the receiver of x.M: it walks embedded fields, then
// takes the receiver's address or copies it, as the method wants.
func (in *Interp) receiver(at ast.Node, f *ast.SelectorExpr, sel model.Selection, sc *Scope) Value {
	return in.asReceiver(at, in.embedded(at, f, sel, sc), sel.Obj().(*types.Func))
}

// embedded evaluates x of x.M, or the embedded field of x that has M.
func (in *Interp) embedded(at ast.Node, f *ast.SelectorExpr, sel model.Selection, sc *Scope) Value {
	recv := in.eval(f.X, sc)
	idx := sel.Index()
	for _, i := range idx[:len(idx)-1] {
		recv = in.field(at, recv, i)
	}
	return recv
}

// keepPlaces is called before elems is reordered, and what it returns after.
// A pointer to an element points to its place in the slice, so the structs
// stay where they are and only what they hold moves.
func (in *Interp) keepPlaces(at ast.Node, elems []Value) func() {
	places := append([]Value(nil), elems...)
	return func() {
		moved := make([]Value, len(elems))
		for i, e := range elems {
			moved[i] = copyValue(e)
		}
		copy(elems, places)
		for i := range elems {
			in.moveInto(at, &elems[i], moved[i])
		}
	}
}

// asReceiver is the receiver method gets when it is called on recv.
func (in *Interp) asReceiver(at ast.Node, recv Value, method *types.Func) Value {
	_, wantPtr := recvType(method).(*types.Pointer)
	switch r := recv.(type) {
	case *StructVal:
		if wantPtr {
			return PtrVal{Target: r}
		}
		return copyValue(r)
	case PtrVal:
		if !wantPtr {
			if r.Target == nil {
				in.runtimeErr(at, "invalid memory address or nil pointer dereference")
			}
			return copyValue(r.Target)
		}
		return r
	}
	return copyValue(recv)
}

// callValue calls the function value f, as a library function does with
// the function it is given.
func (in *Interp) callValue(call *ast.CallExpr, f Value, args ...Value) Value {
	return in.invoke(call, in.funcCallable(call, f), args)
}

// funcCallable is what calling the function value v runs.
func (in *Interp) funcCallable(call *ast.CallExpr, v Value) *callable {
	fv, ok := v.(*FuncVal)
	if !ok {
		if isNilValue(v) {
			in.runtimeErr(call, "invalid memory address or nil pointer dereference")
		}
		in.unsupported(call, "calling %s", Format(v))
	}
	if fv.Decl != nil {
		// A method value's receiver was copied when the value was made;
		// each call gets its own copy of that.
		return &callable{kind: callUser, decl: fv.Decl, recv: copyValue(fv.Recv)}
	}
	return &callable{kind: callLit, lit: fv.Lit, env: fv.Env}
}

// closure makes the function value of a literal. It captures the
// variables it uses from the functions around it, by reference.
func (in *Interp) closure(lit *ast.FuncLit, sc *Scope) *FuncVal {
	names := in.freeVars(lit)
	env := &Scope{Names: names, Vals: make([]Value, len(names)), Refs: make([]Cell, len(names))}
	for i, n := range names {
		s, j := sc.lookup(n)
		if s == nil {
			in.unsupported(lit, "the variable %s is not in scope here", n)
		}
		env.Refs[i] = Cell{s, j}
	}
	return &FuncVal{Lit: lit, Env: env}
}

// freeVars lists the local variables a literal uses that are declared
// outside it, in the order they first appear.
func (in *Interp) freeVars(lit *ast.FuncLit) []string {
	if names, ok := in.free[lit]; ok {
		return names
	}
	var names []string
	seen := map[types.Object]bool{}
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		v, ok := in.m.Info.Uses[id].(*types.Var)
		if !ok || v.IsField() || seen[v] {
			return true
		}
		if _, global := in.m.VarIndex[v]; global {
			return true
		}
		if v.Pos() >= lit.Pos() && v.Pos() < lit.End() {
			return true
		}
		seen[v] = true
		names = append(names, id.Name)
		return true
	})
	in.free[lit] = names
	return names
}

// args evaluates a call's arguments as its parameters' types, spreading
// f(g()) where g has several results.
func (in *Interp) args(call *ast.CallExpr, sc *Scope) []Value {
	if len(call.Args) == 1 {
		v := in.evalMulti(call.Args[0], sc)
		if t, ok := v.(Tuple); ok {
			ts := in.typeOf(call.Args[0]).(*types.Tuple)
			out := make([]Value, len(t))
			for i, v := range t {
				out[i] = in.assignTo(v, ts.At(i).Type(), in.paramType(call, i), call.Args[0])
			}
			return out
		}
		return []Value{in.assignTo(copyValue(v), in.typeOf(call.Args[0]), in.paramType(call, 0), call.Args[0])}
	}
	out := make([]Value, len(call.Args))
	for i, a := range call.Args {
		out[i] = in.evalTo(a, sc, in.paramType(call, i))
	}
	return out
}

func (in *Interp) call(call *ast.CallExpr, sc *Scope) Value {
	if tv, ok := in.m.Info.Types[call.Fun]; ok && tv.IsType() {
		return in.convert(call, in.eval(call.Args[0], sc), in.typeOf(call.Args[0]), tv.Type)
	}
	fn := in.resolve(call, sc)
	switch fn.kind {
	case callBuiltin:
		return in.builtin(call, fn.name, sc)
	case callLib:
		switch fn.name {
		case "tla.Yield":
			in.unsupported(call, "tla.Yield can only be a statement of its own in an action, not inside a helper function or a rule")
		case "errors.As":
			return in.errorsAs(call, sc)
		case "tla.Old":
			if in.old == nil {
				in.unsupported(call, "tla.Old outside a //tla:always rule")
			}
			cur, clock := in.globals, in.clock
			in.globals, in.clock = in.old, in.oldClock
			v := in.eval(call.Args[0], sc)
			in.globals, in.clock = cur, clock
			return v
		}
	case callMutexLock:
		mu := fn.recv.(*MutexObj)
		if mu.Held {
			in.unsupported(call, "a mutex.Lock() that waits outside an action's own statements (in a helper or a rule)")
		}
		mu.Held = true
		return Tuple{}
	}
	return in.invoke(call, fn, in.args(call, sc))
}

// invoke runs a resolved function with evaluated arguments.
func (in *Interp) invoke(call *ast.CallExpr, fn *callable, args []Value) Value {
	switch fn.kind {
	case callUser:
		return in.callUser(call, fn.decl, fn.recv, args)
	case callMutexLock:
		mu := fn.recv.(*MutexObj)
		mu.Held = true
		return Tuple{}
	case callMutexUnlock:
		mu := fn.recv.(*MutexObj)
		if !mu.Held {
			in.fail(call, crashFatal, "fatal error: sync: unlock of unlocked mutex")
		}
		mu.Held = false
		return Tuple{}
	case callMutexTryLock:
		mu := fn.recv.(*MutexObj)
		if mu.Held {
			return false
		}
		mu.Held = true
		return true
	case callErrorMethod:
		e, ok := fn.recv.(*ErrorObj)
		if !ok || e == nil {
			in.runtimeErr(call, "invalid memory address or nil pointer dereference")
		}
		return e.Msg
	case callLib:
		if fn.recv != nil {
			args = append([]Value{fn.recv}, args...)
		}
		return in.library(call, fn.name, args)
	case callLit:
		return in.callFunc(call, fn.lit, nil, args, fn.env)
	case callBuiltin:
		if fn.name == "close" { // defer close(ch)
			in.closeChan(call, args[0])
			return Tuple{}
		}
		if fn.name == "panic" {
			in.raise(call, args[0])
		}
		in.unsupported(call, "deferring the builtin %s", fn.name)
	}
	return nil
}

// newCallTask makes the frames for calling fn, a *ast.FuncDecl or an
// *ast.FuncLit whose captured variables are in env.
func (in *Interp) newCallTask(fn ast.Node, recv Value, args []Value, at ast.Node, env *Scope) *Task {
	var sig *types.Signature
	sc := &Scope{Parent: env}
	switch fn := fn.(type) {
	case *ast.FuncDecl:
		sig = in.m.Info.Defs[fn.Name].Type().(*types.Signature)
		if fn.Recv != nil && len(fn.Recv.List) > 0 && len(fn.Recv.List[0].Names) > 0 {
			sc.define(fn.Recv.List[0].Names[0].Name, recv)
		}
	case *ast.FuncLit:
		sig = in.m.Info.Types[fn].Type.(*types.Signature)
	}
	params := sig.Params()
	if sig.Variadic() {
		fixed := params.Len() - 1
		if len(args) >= fixed {
			rest := args[fixed:]
			if call, ok := at.(*ast.CallExpr); ok && call.Ellipsis.IsValid() {
				// f(xs...) passes the slice itself
			} else {
				elems := append([]Value{}, rest...)
				var sl Value = SliceVal{}
				if len(elems) > 0 {
					sl = SliceVal{Arr: &ArrayObj{Elems: elems}, Len: len(elems), Cap: len(elems)}
				}
				args = append(args[:fixed:fixed], sl)
			}
		}
	}
	for i := 0; i < params.Len(); i++ {
		if i < len(args) {
			sc.define(params.At(i).Name(), args[i])
		}
	}
	results := sig.Results()
	for i := 0; i < results.Len(); i++ {
		if name := results.At(i).Name(); name != "" {
			sc.define(name, in.Zero(results.At(i).Type(), at))
		}
	}
	return &Task{Frames: []*Frame{{Kind: frameFunc, Node: fn, Scopes: []*Scope{sc}}}}
}

func (in *Interp) callUser(call ast.Node, decl *ast.FuncDecl, recv Value, args []Value) Value {
	if decl.Body == nil {
		in.unsupported(call, "the function %s has no body", decl.Name.Name)
	}
	return in.callFunc(call, decl, recv, args, nil)
}

// callFunc runs a declared function or a literal to its end.
func (in *Interp) callFunc(call ast.Node, fn ast.Node, recv Value, args []Value, env *Scope) Value {
	t := in.newCallTask(fn, recv, args, call, env)
	t.panic, in.next = in.next, nil
	status, results := in.run(t, true)
	if status != statusDone {
		name := "a function literal"
		if decl, ok := fn.(*ast.FuncDecl); ok {
			name = decl.Name.Name
		}
		in.unsupported(call, "%s waits (tla.Yield or a mutex), but only an action's own statements may wait", name)
	}
	if len(results) == 1 {
		return results[0]
	}
	return results
}

// CallRule evaluates a rule function (no parameters) in state s.
func (in *Interp) CallRule(decl *ast.FuncDecl, s *State) (Value, error) {
	return in.callRule(decl, s)
}

// CallStepRule evaluates a rule about a step from state old, for tla.Old.
func (in *Interp) CallStepRule(decl *ast.FuncDecl, step *Step, old *State) (Value, error) {
	in.old, in.oldClock, in.same = old.Globals, old.Clock, step.same
	defer func() { in.old, in.oldClock, in.same = nil, 0, nil }()
	return in.callRule(decl, step.Next)
}

func (in *Interp) callRule(decl *ast.FuncDecl, s *State) (v Value, err error) {
	defer in.catch(&err)
	in.globals = s.Globals
	in.cur = nil // a rule reads the state; it does not send, receive or start goroutines
	in.clock = s.Clock
	in.steps, in.once = 0, nil
	return in.callUser(decl, decl, nil, nil), nil
}

// toFloat converts an integer in one rounding: by way of float64, a
// float32 would be rounded twice.
func toFloat[T int64 | uint64](x T, t types.Type) float64 {
	if b := t.Underlying().(*types.Basic); b.Kind() == types.Float32 {
		return float64(float32(x))
	}
	return float64(x)
}

func (in *Interp) convert(at ast.Node, v Value, from, t types.Type) Value {
	v = in.assignTo(v, from, t, at)
	switch u := t.Underlying().(type) {
	case *types.Basic:
		info := u.Info()
		switch x := v.(type) {
		case int64:
			switch {
			case info&types.IsString != 0:
				if x != int64(rune(x)) {
					return string(rune(-1))
				}
				return string(rune(x))
			case info&types.IsFloat != 0:
				return toFloat(x, t)
			case info&types.IsInteger != 0:
				return wrap(x, t)
			}
		case uint64:
			switch {
			case info&types.IsString != 0:
				return string(rune(-1)) // no code point is that large
			case info&types.IsFloat != 0:
				return toFloat(x, t)
			case info&types.IsInteger != 0:
				return wrap(int64(x), t)
			}
		case float64:
			switch {
			case info&types.IsUnsigned != 0 && x > math.MaxInt64:
				return wrap(int64(uint64(x)), t)
			case info&types.IsInteger != 0:
				return wrap(int64(x), t)
			case info&types.IsFloat != 0:
				return roundFloat(x, t)
			}
		case string, bool:
			return x
		}
	case *types.Slice:
		if s, ok := v.(string); ok {
			var elems []Value
			if b, ok := u.Elem().Underlying().(*types.Basic); ok && b.Kind() == types.Int32 {
				for _, r := range s {
					elems = append(elems, int64(r))
				}
			} else {
				for i := 0; i < len(s); i++ {
					elems = append(elems, int64(s[i]))
				}
			}
			if elems == nil {
				elems = []Value{}
			}
			return SliceVal{Arr: &ArrayObj{Elems: elems}, Len: len(elems), Cap: len(elems)}
		}
		return v
	case *types.Interface:
		return v
	default:
		if sv, ok := v.(*StructVal); ok {
			c := copyValue(sv).(*StructVal)
			c.Type = t
			return c
		}
		return v
	}
	if s, ok := v.(SliceVal); ok {
		if b, ok := t.Underlying().(*types.Basic); ok && b.Info()&types.IsString != 0 {
			var sb strings.Builder
			for _, e := range s.elems() {
				if bt, ok := s.Arr.Elems[0].(int64); ok && bt > 255 {
					sb.WriteRune(rune(e.(int64)))
				} else {
					sb.WriteByte(byte(e.(int64)))
				}
			}
			return sb.String()
		}
	}
	in.unsupported(at, "converting %s to %s", Format(v), t)
	return nil
}

// ---- builtins ----

// growCap is the capacity append gives a slice of capacity old that must
// hold needed elements. It depends on the runtime's allocation sizes, and
// decides which slices share an array later, so the runtime itself is asked.
func growCap(old, needed int, elem types.Type) int {
	size := goSizes.Sizeof(elem)
	word := reflect.TypeOf(byte(0))
	if hasPointers(elem) {
		word, size = reflect.TypeOf((*byte)(nil)), size/8
	}
	s := reflect.MakeSlice(reflect.SliceOf(reflect.ArrayOf(int(size), word)), old, old)
	return reflect.AppendSlice(s, reflect.MakeSlice(s.Type(), needed-old, needed-old)).Cap()
}

var goSizes = types.SizesFor("gc", "amd64")

const (
	maxAlloc = 1 << 48 // the bytes Go lets one object have
	maxElems = 1 << 24 // the elements tla-go lets a slice or string have
)

func hasPointers(t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return u.Info()&types.IsString != 0
	case *types.Array:
		return u.Len() > 0 && hasPointers(u.Elem())
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if hasPointers(u.Field(i).Type()) {
				return true
			}
		}
		return false
	}
	return true
}

func (in *Interp) appendValues(at ast.Node, s SliceVal, vals []Value, elem types.Type) SliceVal {
	if len(vals) == 0 {
		return s
	}
	if s.Arr != nil && s.Len+len(vals) <= s.Cap {
		for i, v := range vals {
			in.setSlot(at, &s.Arr.Elems[s.Off+s.Len+i], v)
		}
		s.Len += len(vals)
		return s
	}
	n := s.Len + len(vals)
	c := growCap(s.Cap, n, elem)
	elems := make([]Value, c)
	for i, v := range append(s.elems()[:s.Len:s.Len], vals...) { // structs are copied into the new array
		elems[i] = copyValue(v)
	}
	return SliceVal{Arr: &ArrayObj{Elems: elems}, Len: n, Cap: c}
}

func (in *Interp) builtin(call *ast.CallExpr, name string, sc *Scope) Value {
	switch name {
	case "len", "cap":
		switch v := in.eval(call.Args[0], sc).(type) {
		case string:
			return int64(len(v))
		case SliceVal:
			if name == "cap" {
				return int64(v.Cap)
			}
			return int64(v.Len)
		case *ArrayVal:
			return int64(len(v.Elems))
		case *MapObj:
			if v == nil {
				return int64(0)
			}
			return int64(len(v.Entries))
		case *ChanObj:
			if v == nil || v.Timer != nil { // a timer's channel has no buffer (Go 1.23)
				return int64(0)
			}
			if name == "cap" {
				return int64(v.Cap)
			}
			return int64(len(v.Buf))
		}
	case "append":
		s, ok := in.eval(call.Args[0], sc).(SliceVal)
		if !ok {
			in.unsupported(call, "append to this value")
		}
		var vals []Value
		if call.Ellipsis.IsValid() {
			switch more := in.eval(call.Args[1], sc).(type) {
			case SliceVal:
				for _, v := range more.elems() { // copies: s may share the array
					vals = append(vals, copyValue(v))
				}
			case string:
				for i := 0; i < len(more); i++ {
					vals = append(vals, int64(more[i]))
				}
			}
		} else {
			et := in.typeOf(call).Underlying().(*types.Slice).Elem()
			for _, a := range call.Args[1:] {
				var v Value
				if lit, ok := a.(*ast.CompositeLit); ok && lit.Type == nil {
					v = in.compositeLit(lit, et, sc)
				} else {
					v = in.evalTo(a, sc, et)
				}
				vals = append(vals, v)
			}
		}
		// fill the zero tail lazily created by growCap
		et := in.typeOf(call).Underlying().(*types.Slice).Elem()
		out := in.appendValues(call, s, vals, et)
		if out.Arr == nil {
			return out // nothing appended to a nil slice
		}
		for i := out.Off + out.Len; i < len(out.Arr.Elems); i++ {
			if out.Arr.Elems[i] == nil {
				out.Arr.Elems[i] = in.Zero(et, call)
			}
		}
		return out
	case "close":
		in.closeChan(call, in.eval(call.Args[0], sc))
		return Tuple{}
	case "delete":
		m, _ := in.eval(call.Args[0], sc).(*MapObj)
		k := in.evalTo(call.Args[1], sc, in.typeOf(call.Args[0]).Underlying().(*types.Map).Key())
		in.checkKey(k, call.Args[1])
		if m != nil {
			if e := in.same.find(m, k); e != nil {
				delete(m.Entries, keyString(e.Key))
			}
		}
		return Tuple{}
	case "clear":
		switch v := in.eval(call.Args[0], sc).(type) {
		case *MapObj:
			if v != nil {
				for k := range v.Entries {
					delete(v.Entries, k)
				}
			}
		case SliceVal:
			et := in.typeOf(call.Args[0]).Underlying().(*types.Slice).Elem()
			for i := 0; i < v.Len; i++ {
				in.moveInto(call, &v.Arr.Elems[v.Off+i], in.Zero(et, call))
			}
		}
		return Tuple{}
	case "make":
		t := in.m.Info.Types[call.Args[0]].Type
		switch u := t.Underlying().(type) {
		case *types.Map:
			in.checkMapKey(u.Key(), call)
			return newMap()
		case *types.Chan:
			return in.makeChan(call, u, sc)
		case *types.Slice:
			n := 0
			if len(call.Args) > 1 {
				n = int(in.evalInt(call.Args[1], sc))
			}
			c := n
			if len(call.Args) > 2 {
				c = int(in.evalInt(call.Args[2], sc))
			}
			most := maxAlloc
			if size := int(goSizes.Sizeof(u.Elem())); size > 0 {
				most /= size
			}
			if n < 0 || n > most {
				in.runtimeErr(call, "makeslice: len out of range")
			}
			if c < n || c > most {
				in.runtimeErr(call, "makeslice: cap out of range")
			}
			if c > maxElems {
				in.unsupported(call, "a slice of %d elements", c)
			}
			elems := make([]Value, c)
			for i := range elems {
				elems[i] = in.Zero(u.Elem(), call)
			}
			return SliceVal{Arr: &ArrayObj{Elems: elems}, Len: n, Cap: c}
		}
		in.unsupported(call, "make of %s", t)
	case "new":
		t := in.m.Info.Types[call.Args[0]].Type
		z := in.Zero(t, call)
		if isSyncObj(z) {
			return SyncPtr{Obj: z}
		}
		if sv, ok := z.(*StructVal); ok {
			return PtrVal{Target: sv}
		}
		in.unsupported(call, "new(%s): pointers to values other than structs", t)
	case "copy":
		dst, _ := in.eval(call.Args[0], sc).(SliceVal)
		var src []Value
		switch s := in.eval(call.Args[1], sc).(type) {
		case SliceVal:
			for _, e := range s.elems() { // copies: the two may overlap
				src = append(src, copyValue(e))
			}
		case string:
			for i := 0; i < len(s); i++ {
				src = append(src, int64(s[i]))
			}
		}
		n := min(dst.Len, len(src))
		for i := 0; i < n; i++ {
			in.setSlot(call, &dst.Arr.Elems[dst.Off+i], src[i])
		}
		return int64(n)
	case "min", "max":
		best := in.eval(call.Args[0], sc)
		for _, a := range call.Args[1:] {
			best = pickValue(name, best, in.eval(a, sc))
		}
		return best
	case "panic":
		v := in.evalTo(call.Args[0], sc, types.Universe.Lookup("any").Type())
		in.raise(call, v)
	case "recover":
		return in.recover()
	case "print", "println":
		for _, a := range call.Args {
			in.eval(a, sc)
		}
		return Tuple{}
	}
	in.unsupported(call, "the builtin %s here", name)
	return nil
}

// ---- library ----

// what strconv's errors wrap
var (
	errSyntax = &ErrorObj{Msg: strconv.ErrSyntax.Error()}
	errRange  = &ErrorObj{Msg: strconv.ErrRange.Error()}
)

func strArg(v Value) string { s, _ := v.(string); return s }

func sliceOfStrings(ss []string) SliceVal {
	elems := make([]Value, len(ss))
	for i, s := range ss {
		elems[i] = s
	}
	return SliceVal{Arr: &ArrayObj{Elems: elems}, Len: len(elems), Cap: len(elems)}
}

func (in *Interp) library(call *ast.CallExpr, name string, a []Value) Value {
	if v, ok := in.rwMutexLibrary(call, name, a); ok {
		return v
	}
	if v, ok := in.waitGroupLibrary(call, name, a); ok {
		return v
	}
	if v, ok := in.timerLibrary(call, name, a); ok {
		return v
	}
	if v, ok := in.timeLibrary(call, name, a); ok {
		return v
	}
	s := func(i int) string { return strArg(a[i]) }
	switch name {
	case "tla.Assume":
		if !a[0].(bool) {
			panic(&Refusal{Pos: in.m.Pos(call.Pos()), Msg: "tla.Assume refused the call"})
		}
		return Tuple{}
	case "tla.Old":
		return a[0]
	case "tla.SetScheduler":
		return Tuple{}
	case "strings.Contains":
		return strings.Contains(s(0), s(1))
	case "strings.HasPrefix":
		return strings.HasPrefix(s(0), s(1))
	case "strings.HasSuffix":
		return strings.HasSuffix(s(0), s(1))
	case "strings.Index":
		return int64(strings.Index(s(0), s(1)))
	case "strings.LastIndex":
		return int64(strings.LastIndex(s(0), s(1)))
	case "strings.IndexByte":
		return int64(strings.IndexByte(s(0), byte(a[1].(int64))))
	case "strings.LastIndexByte":
		return int64(strings.LastIndexByte(s(0), byte(a[1].(int64))))
	case "strings.ContainsRune":
		return strings.ContainsRune(s(0), rune(a[1].(int64)))
	case "strings.ContainsAny":
		return strings.ContainsAny(s(0), s(1))
	case "strings.Compare":
		return int64(strings.Compare(s(0), s(1)))
	case "strings.Cut":
		before, after, found := strings.Cut(s(0), s(1))
		return Tuple{before, after, found}
	case "strings.ToUpper":
		return strings.ToUpper(s(0))
	case "strings.ToLower":
		return strings.ToLower(s(0))
	case "strings.TrimSpace":
		return strings.TrimSpace(s(0))
	case "strings.Trim":
		return strings.Trim(s(0), s(1))
	case "strings.TrimPrefix":
		return strings.TrimPrefix(s(0), s(1))
	case "strings.TrimSuffix":
		return strings.TrimSuffix(s(0), s(1))
	case "strings.Repeat":
		n := a[1].(int64)
		if n < 0 {
			in.fail(call, crashString, "strings: negative Repeat count")
		}
		if len(s(0)) > 0 && n > maxElems/int64(len(s(0))) {
			in.unsupported(call, "a string of more than %d bytes", maxElems)
		}
		return strings.Repeat(s(0), int(n))
	case "strings.Replace":
		return strings.Replace(s(0), s(1), s(2), int(a[3].(int64)))
	case "strings.ReplaceAll":
		return strings.ReplaceAll(s(0), s(1), s(2))
	case "strings.Count":
		return int64(strings.Count(s(0), s(1)))
	case "strings.EqualFold":
		return strings.EqualFold(s(0), s(1))
	case "strings.Split":
		return sliceOfStrings(strings.Split(s(0), s(1)))
	case "strings.Fields":
		return sliceOfStrings(strings.Fields(s(0)))
	case "strings.Join":
		var parts []string
		for _, e := range a[0].(SliceVal).elems() {
			parts = append(parts, e.(string))
		}
		return strings.Join(parts, s(1))
	case "cmp.Compare":
		return int64(compareValues(a[0], a[1]))
	case "cmp.Less":
		return compareValues(a[0], a[1]) < 0
	case "strconv.Itoa":
		return strconv.Itoa(int(a[0].(int64)))
	case "strconv.FormatInt":
		return strconv.FormatInt(a[0].(int64), int(a[1].(int64)))
	case "strconv.Quote":
		return strconv.Quote(s(0))
	case "strconv.Atoi":
		n, err := strconv.Atoi(s(0))
		if err != nil {
			wrap := errSyntax
			if errors.Is(err, strconv.ErrRange) {
				wrap = errRange
			}
			return Tuple{int64(n), &ErrorObj{Msg: err.Error(), Wrap: wrap}} // the nearest int, if out of range
		}
		return Tuple{int64(n), Nil{}}
	case "errors.New":
		return &ErrorObj{Msg: s(0)}
	case "errors.Is":
		return in.errorIs(call, a[0], a[1])
	case "errors.Unwrap":
		return in.unwrap(call, a[0], false)
	case "fmt.Sprintf":
		return in.sprintf(call, s(0), fmtArgs(call, a, 1))
	case "fmt.Sprint", "fmt.Sprintln":
		return in.sprint(call, fmtArgs(call, a, 0), name == "fmt.Sprintln")
	case "fmt.Errorf":
		return in.errorf(call, s(0), fmtArgs(call, a, 1))
	case "fmt.Println", "fmt.Printf", "fmt.Print":
		return Tuple{}
	case "slices.Contains":
		for _, e := range a[0].(SliceVal).elems() {
			if in.equal(call, e, a[1]) {
				return true
			}
		}
		return false
	case "slices.Index":
		for i, e := range a[0].(SliceVal).elems() {
			if in.equal(call, e, a[1]) {
				return int64(i)
			}
		}
		return int64(-1)
	case "slices.Sort", "sort.Ints", "sort.Strings":
		elems := a[0].(SliceVal).elems()
		sort.SliceStable(elems, func(i, j int) bool { return compareValues(elems[i], elems[j]) < 0 })
		return Tuple{}
	case "slices.SortFunc", "slices.SortStableFunc":
		elems := a[0].(SliceVal).elems()
		defer in.keepPlaces(call, elems)()
		cmp := func(x, y Value) int {
			return int(in.callValue(call, a[1], copyValue(x), copyValue(y)).(int64))
		}
		if name == "slices.SortFunc" {
			pdqsortCmpFunc(elems, 0, len(elems), bits.Len(uint(len(elems))), cmp)
		} else {
			stableCmpFunc(elems, len(elems), cmp)
		}
		return Tuple{}
	case "sort.Slice", "sort.SliceStable":
		x, _ := a[0].(IfaceVal)
		sl, ok := x.Val.(SliceVal)
		if !ok {
			in.unsupported(call, "%s on %s", name, Format(a[0]))
		}
		elems := sl.elems()
		defer in.keepPlaces(call, elems)()
		data := lessSwap{
			Less: func(i, j int) bool { return in.callValue(call, a[1], int64(i), int64(j)).(bool) },
			Swap: func(i, j int) { elems[i], elems[j] = elems[j], elems[i] },
		}
		if name == "sort.Slice" {
			pdqsort_func(data, 0, len(elems), bits.Len(uint(len(elems))))
		} else {
			stable_func(data, len(elems))
		}
		return Tuple{}
	case "slices.IndexFunc", "slices.ContainsFunc":
		for i, e := range a[0].(SliceVal).elems() {
			if in.callValue(call, a[1], copyValue(e)).(bool) {
				if name == "slices.ContainsFunc" {
					return true
				}
				return int64(i)
			}
		}
		if name == "slices.ContainsFunc" {
			return false
		}
		return int64(-1)
	case "slices.Reverse":
		elems := a[0].(SliceVal).elems()
		defer in.keepPlaces(call, elems)()
		for i, j := 0, len(elems)-1; i < j; i, j = i+1, j-1 {
			elems[i], elems[j] = elems[j], elems[i]
		}
		return Tuple{}
	case "slices.Max", "slices.Min":
		elems := a[0].(SliceVal).elems()
		if len(elems) == 0 {
			in.fail(call, crashString, "%s: empty list", name)
		}
		best := elems[0]
		for _, e := range elems[1:] {
			best = pickValue(strings.ToLower(strings.TrimPrefix(name, "slices.")), best, e)
		}
		return best
	}
	in.unsupported(call, "the library function %s", name)
	return nil
}
