package interp

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"sort"
	"strconv"
	"strings"
)

// IfaceVal is an interface that holds something: a value and its type. An
// interface that holds nothing is Nil. An error made by errors.New or
// fmt.Errorf stays a bare *ErrorObj, whose type is the library's own.
//
// What an interface holds never changes: Go copies a value into it, and
// copies it out again.
type IfaceVal struct {
	T   *DynType
	Val Value
}

// DynType is the type of what an interface holds.
type DynType struct {
	Type types.Type
	Key  string // the same for two types exactly when they are identical
}

func isInterface(t types.Type) bool {
	if t == nil {
		return false
	}
	_, param := types.Unalias(t).(*types.TypeParam) // its Underlying is its constraint
	return !param && types.IsInterface(t)
}

// dynType returns the DynType of t.
func (in *Interp) dynType(t types.Type) *DynType {
	d := in.dyn[t]
	if d == nil {
		var b strings.Builder
		writeType(&b, t)
		d = &DynType{Type: t, Key: b.String()}
		in.dyn[t] = d
	}
	return d
}

// writeType writes a type so that only identical types look the same:
// types.TypeString keeps aliases, and prints two local types that have one
// name alike.
func writeType(b *strings.Builder, t types.Type) {
	list := func(open string, n int, at func(int), end string) {
		b.WriteString(open)
		for i := 0; i < n; i++ {
			at(i)
			b.WriteString(",")
		}
		b.WriteString(end)
	}
	switch t := types.Unalias(t).(type) {
	case *types.Basic:
		b.WriteString(types.Typ[t.Kind()].Name()) // byte is uint8
	case *types.Named:
		obj := t.Obj()
		if obj.Pkg() != nil {
			b.WriteString(obj.Pkg().Path() + ".")
		}
		b.WriteString(obj.Name())
		if obj.Pkg() != nil && obj.Parent() != obj.Pkg().Scope() {
			b.WriteString("#" + strconv.Itoa(int(obj.Pos())))
		}
		if args := t.TypeArgs(); args.Len() > 0 {
			list("<", args.Len(), func(i int) { writeType(b, args.At(i)) }, ">")
		}
	case *types.Pointer:
		b.WriteString("*")
		writeType(b, t.Elem())
	case *types.Slice:
		b.WriteString("[]")
		writeType(b, t.Elem())
	case *types.Array:
		fmt.Fprintf(b, "[%d]", t.Len())
		writeType(b, t.Elem())
	case *types.Map:
		b.WriteString("map[")
		writeType(b, t.Key())
		b.WriteString("]")
		writeType(b, t.Elem())
	case *types.Chan:
		fmt.Fprintf(b, "chan%d(", t.Dir())
		writeType(b, t.Elem())
		b.WriteString(")")
	case *types.Signature:
		tuple := func(tup *types.Tuple) {
			list("(", tup.Len(), func(i int) { writeType(b, tup.At(i).Type()) }, ")")
		}
		b.WriteString("func")
		if t.Variadic() {
			b.WriteString("...")
		}
		tuple(t.Params())
		tuple(t.Results())
	case *types.Struct:
		list("struct{", t.NumFields(), func(i int) {
			f := t.Field(i)
			if !f.Exported() && f.Pkg() != nil {
				b.WriteString(f.Pkg().Path() + ".")
			}
			fmt.Fprintf(b, "%s %t %q ", f.Name(), f.Embedded(), t.Tag(i))
			writeType(b, f.Type())
		}, "}")
	case *types.Interface:
		methods := make([]*types.Func, t.NumMethods())
		for i := range methods {
			methods[i] = t.Method(i)
		}
		sort.Slice(methods, func(i, j int) bool { return methods[i].Id() < methods[j].Id() })
		list("interface{", len(methods), func(i int) {
			b.WriteString(methods[i].Id())
			writeType(b, methods[i].Type())
		}, "}")
	default:
		b.WriteString(t.String())
	}
}

// typeName is how Go's own messages name a type.
func typeName(t types.Type) string {
	return strings.ReplaceAll(types.TypeString(t, (*types.Package).Name), "interface{", "interface {")
}

// assignTo turns v, an expression's value of type from, into what a place
// of type to stores. A value that goes into an interface takes its type
// along. An untyped nil becomes the nil slice, map or pointer it is stored
// as, so it behaves, prints and counts as one state the same way however it
// was made.
func (in *Interp) assignTo(v Value, from, to types.Type, at ast.Node) Value {
	if to == nil {
		return v
	}
	if isInterface(to) {
		if from == nil || isInterface(from) || from == types.Typ[types.UntypedNil] {
			return v
		}
		from = types.Default(from)
		if _, ok := types.Unalias(from).(*types.TypeParam); ok {
			in.unsupported(at, "a type parameter's value in an interface")
		}
		return IfaceVal{T: in.dynType(from), Val: copyValue(v)}
	}
	if _, ok := v.(Nil); ok {
		switch to.Underlying().(type) {
		case *types.Slice, *types.Map, *types.Pointer, *types.Chan:
			return in.Zero(to, at)
		}
	}
	return v
}

// evalTo evaluates e for a place of type to: a copy, converted as Go
// converts what it assigns.
func (in *Interp) evalTo(e ast.Expr, sc *Scope, to types.Type) Value {
	return in.assignTo(copyValue(in.eval(e, sc)), in.typeOf(e), to, e)
}

// evalAll evaluates the right side of an assignment to n places, and says
// the type of each value.
func (in *Interp) evalAll(rhs []ast.Expr, n int, sc *Scope) ([]Value, []types.Type) {
	vals, ts := make([]Value, 0, n), make([]types.Type, 0, n)
	if len(rhs) != 1 || n == 1 {
		for _, r := range rhs {
			vals = append(vals, copyValue(in.eval(r, sc)))
			ts = append(ts, in.typeOf(r))
		}
		return vals, ts
	}
	var v Value
	switch r := ast.Unparen(rhs[0]).(type) {
	case *ast.IndexExpr:
		v = in.index(r, sc, true)
	case *ast.TypeAssertExpr:
		v = in.typeAssert(r, sc, true)
	default:
		v = in.evalMulti(r, sc)
	}
	tup, ok := v.(Tuple)
	tt, isTuple := in.typeOf(rhs[0]).(*types.Tuple)
	if !ok || !isTuple || len(tup) != n || tt.Len() != n {
		in.unsupported(rhs[0], "this assignment")
	}
	for i := range tup {
		vals = append(vals, copyValue(tup[i]))
		ts = append(ts, tt.At(i).Type())
	}
	return vals, ts
}

// paramType is the type of a call's i-th argument, or nil if it has none.
func (in *Interp) paramType(call *ast.CallExpr, i int) types.Type {
	t := in.typeOf(call.Fun)
	if t == nil {
		return nil
	}
	sig, ok := t.Underlying().(*types.Signature)
	if !ok {
		return nil
	}
	last := sig.Params().Len() - 1
	switch {
	case sig.Variadic() && i >= last && !call.Ellipsis.IsValid():
		if s, ok := sig.Params().At(last).Type().(*types.Slice); ok {
			return s.Elem()
		}
		return nil
	case i <= last:
		return sig.Params().At(i).Type()
	}
	return nil
}

// ---- comparing ----

// uncomparable is the panic of comparing two interfaces that hold one type
// that has no ==.
type uncomparable struct{ t types.Type }

// equal is ==, which panics on an interface that holds a slice, a map or a
// function.
func (in *Interp) equal(at ast.Node, x, y Value) bool {
	defer func() {
		if r := recover(); r != nil {
			u, ok := r.(uncomparable)
			if !ok {
				panic(r)
			}
			if holdsSync(u.t) {
				in.unsupported(at, "comparing values that hold a sync.Mutex, RWMutex or WaitGroup")
			}
			in.runtimeErr(at, "comparing uncomparable type %s", typeName(u.t))
		}
	}()
	return in.same.equal(x, y)
}

// checkKey refuses a map key that holds, in an interface, what Go or
// tla-go can't have as a key.
func (in *Interp) checkKey(k Value, at ast.Node) {
	switch k := k.(type) {
	case IfaceVal:
		if !types.Comparable(k.T.Type) {
			in.runtimeErr(at, "hash of unhashable type %s", typeName(k.T.Type))
		}
		in.checkMapKey(k.T.Type, at)
		in.checkKey(k.Val, at)
	case *StructVal:
		for _, f := range k.Fields {
			in.checkKey(f, at)
		}
	case *ArrayVal:
		for _, e := range k.Elems {
			in.checkKey(e, at)
		}
	}
}

// ---- methods ----

func recvType(m *types.Func) types.Type { return m.Type().(*types.Signature).Recv().Type() }

// dispatch finds the method an interface's method m runs: that of the value
// v, which the interface holds.
func (in *Interp) dispatch(at ast.Node, v Value, m *types.Func) *callable {
	switch d := v.(type) {
	case Nil, nil:
		in.runtimeErr(at, "invalid memory address or nil pointer dereference")
	case *ErrorObj:
		switch m.Name() {
		case "Error":
			return &callable{kind: callErrorMethod, recv: d}
		case "Unwrap":
			return &callable{kind: callLib, name: "errors.Unwrap", recv: d}
		}
	case IfaceVal:
		obj, path, _ := types.LookupFieldOrMethod(d.T.Type, false, m.Pkg(), m.Name())
		f, ok := obj.(*types.Func)
		if !ok {
			break
		}
		recv := d.Val
		for _, i := range path[:len(path)-1] {
			recv = in.field(at, recv, i)
		}
		if isInterface(recvType(f)) { // a struct that embeds an interface
			return in.dispatch(at, recv, f)
		}
		return in.method(at, f, in.asReceiver(at, recv, f))
	}
	in.unsupported(at, "calling the method %s of %s", m.Name(), Format(v))
	return nil
}

// method is what calling the method m of a type, not of an interface, runs.
func (in *Interp) method(at ast.Node, m *types.Func, recv Value) *callable {
	if decl := in.m.Funcs[m]; decl != nil {
		return &callable{kind: callUser, decl: decl, recv: recv}
	}
	t := recvType(m)
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	if named, ok := t.(*types.Named); ok && m.Pkg() != nil && m.Pkg().Path() == "time" {
		return &callable{kind: callLib, name: "time." + named.Obj().Name() + "." + m.Name(), recv: recv}
	}
	if syncName(t) != "" {
		in.unsupported(at, "calling %s through an interface", m.FullName())
	}
	in.unsupported(at, "the method %s", m.FullName())
	return nil
}

// methodValue is x.M used as a value.
func (in *Interp) methodValue(e *ast.SelectorExpr, sel *types.Selection, sc *Scope) Value {
	m := sel.Obj().(*types.Func)
	if !isInterface(recvType(m)) {
		if decl := in.m.Funcs[m]; decl != nil && decl.Body != nil {
			return &FuncVal{Decl: decl, Recv: in.receiver(e, e, sel, sc)}
		}
		in.unsupported(e, "this method used as a value")
	}
	fn := in.dispatch(e, in.embedded(e, e, sel, sc), m)
	if fn.kind != callUser || fn.decl.Body == nil {
		in.unsupported(e, "this method used as a value")
	}
	via := "interface"
	if named, ok := types.Unalias(sel.Recv()).(*types.Named); ok && isInterface(named) {
		via = named.Obj().Name()
	} else if named, ok := types.Unalias(recvType(m)).(*types.Named); ok {
		via = named.Obj().Name()
	}
	return &FuncVal{Decl: fn.decl, Recv: fn.recv, Via: via + "." + m.Name()}
}

// ---- assertions ----

// holds reports whether the interface value x holds a t, or, where t is an
// interface, something that has t's methods.
func (in *Interp) holds(x Value, t types.Type) bool {
	iface, _ := t.Underlying().(*types.Interface)
	switch x := x.(type) {
	case *ErrorObj:
		if !isInterface(t) || x == nil {
			return false
		}
		for i := 0; i < iface.NumMethods(); i++ {
			m := iface.Method(i)
			if m.Name() != "Error" && !(m.Name() == "Unwrap" && !isNilValue(x.Wrap)) || !in.isErrorMethod(m) {
				return false
			}
		}
		return true
	case IfaceVal:
		if isInterface(t) {
			return types.Implements(x.T.Type, iface)
		}
		return x.T.Key == in.dynType(t).Key
	}
	return false
}

// isErrorMethod reports whether an interface's Error or Unwrap has the type
// the library's errors give theirs.
func (in *Interp) isErrorMethod(m *types.Func) bool {
	want := types.Type(types.Typ[types.String])
	if m.Name() == "Unwrap" {
		want = errorType
	}
	return hasSignature(m, nil, want)
}

var errorType = types.Universe.Lookup("error").Type()

func hasSignature(m *types.Func, param, result types.Type) bool {
	sig := m.Type().(*types.Signature)
	if param == nil && sig.Params().Len() != 0 || sig.Results().Len() != 1 || !types.Identical(sig.Results().At(0).Type(), result) {
		return false
	}
	return param == nil || sig.Params().Len() == 1 && !sig.Variadic() && types.Identical(sig.Params().At(0).Type(), param)
}

// as is what an interface value x that holds a t gives as a t.
func as(x Value, t types.Type) Value {
	if v, ok := x.(IfaceVal); ok && !isInterface(t) {
		return v.Val
	}
	return x
}

func (in *Interp) typeAssert(e *ast.TypeAssertExpr, sc *Scope, commaOK bool) Value {
	x := in.eval(e.X, sc)
	t := in.typeOf(e.Type)
	if in.holds(x, t) {
		if commaOK {
			return Tuple{as(x, t), true}
		}
		return as(x, t)
	}
	if commaOK {
		return Tuple{in.Zero(t, e), false}
	}
	static := typeName(in.typeOf(e.X))
	if static == "any" {
		static = "interface {}"
	}
	switch v := x.(type) {
	case IfaceVal:
		if iface, ok := t.Underlying().(*types.Interface); ok {
			missing, _ := types.MissingMethod(v.T.Type, iface, true)
			in.runtimeErr(e, "interface conversion: %s is not %s: missing method %s", typeName(v.T.Type), typeName(t), missing.Name())
		}
		in.runtimeErr(e, "interface conversion: %s is %s, not %s", static, typeName(v.T.Type), typeName(t))
	case *ErrorObj:
		in.runtimeErr(e, "interface conversion: %s is an error of the standard library, not %s", static, typeName(t))
	}
	if isInterface(t) {
		static = "interface"
	}
	in.runtimeErr(e, "interface conversion: %s is nil, not %s", static, typeName(t))
	return nil
}

func (in *Interp) typeSwitch(t *Task, s *ast.TypeSwitchStmt, sc *Scope, label string) {
	init := &Scope{Parent: sc}
	if s.Init != nil {
		in.simple(s.Init, init)
	}
	var x Value
	name := ""
	switch a := s.Assign.(type) {
	case *ast.ExprStmt:
		x = in.eval(ast.Unparen(a.X).(*ast.TypeAssertExpr).X, init)
	case *ast.AssignStmt:
		x = in.eval(ast.Unparen(a.Rhs[0]).(*ast.TypeAssertExpr).X, init)
		name = a.Lhs[0].(*ast.Ident).Name
	}
	chosen := -1
	var as1 types.Type // the type of a clause that names one type
clauses:
	for i, c := range s.Body.List {
		clause := c.(*ast.CaseClause)
		if clause.List == nil {
			chosen = i
			continue
		}
		for _, e := range clause.List {
			if tv := in.m.Info.Types[e]; tv.IsNil() {
				if !isNilValue(x) {
					continue
				}
			} else if !in.holds(x, tv.Type) {
				continue
			} else if len(clause.List) == 1 {
				as1 = tv.Type
			}
			chosen = i
			break clauses
		}
	}
	if chosen < 0 {
		return
	}
	body := &Scope{Parent: init}
	if name != "" {
		if as1 != nil {
			x = as(x, as1)
		}
		body.define(name, copyValue(x))
	}
	t.Frames = append(t.Frames, &Frame{Kind: frameSwitch, Node: s.Body.List[chosen], Clause: chosen, Label: label, Scopes: []*Scope{init, body}})
}

// ---- errors ----

// errorMethod finds the method name of an error the model defines, if it
// has the type package errors looks for.
func (in *Interp) errorMethod(at ast.Node, err Value, name string, param, result types.Type) *callable {
	v, ok := err.(IfaceVal)
	if !ok {
		return nil
	}
	obj, _, _ := types.LookupFieldOrMethod(v.T.Type, false, nil, name)
	m, ok := obj.(*types.Func)
	if !ok || !hasSignature(m, param, result) {
		return nil
	}
	return in.dispatch(at, v, m)
}

// unwrap is errors.Unwrap. all says whether errors.Is or As asks, which
// also look at an Unwrap that returns several errors.
func (in *Interp) unwrap(call *ast.CallExpr, err Value, all bool) Value {
	if e, ok := err.(*ErrorObj); ok && e != nil && e.Wrap != nil {
		return e.Wrap
	}
	if m := in.errorMethod(call, err, "Unwrap", nil, errorType); m != nil {
		return in.invoke(call, m, nil)
	}
	if all && in.errorMethod(call, err, "Unwrap", nil, types.NewSlice(errorType)) != nil {
		in.unsupported(call, "an error whose Unwrap returns several errors")
	}
	return Nil{}
}

func (in *Interp) errorIs(call *ast.CallExpr, err, target Value) bool {
	if isNilValue(err) || isNilValue(target) {
		return isNilValue(err) && isNilValue(target)
	}
	t, ok := target.(IfaceVal)
	comparable := !ok || types.Comparable(t.T.Type)
	for ; !isNilValue(err); err = in.unwrap(call, err, true) {
		in.tick(call) // an error may wrap itself
		if comparable && in.equal(call, err, target) {
			return true
		}
		if m := in.errorMethod(call, err, "Is", errorType, types.Typ[types.Bool]); m != nil && in.invoke(call, m, []Value{target}).(bool) {
			return true
		}
	}
	return false
}

// errorsAs is errors.As(err, &x). x is a variable, field or element, which
// need not be a struct, as other pointers' targets are.
func (in *Interp) errorsAs(call *ast.CallExpr, sc *Scope) Value {
	var x ast.Expr
	if len(call.Args) == 2 {
		if u, ok := ast.Unparen(call.Args[1]).(*ast.UnaryExpr); ok && u.Op == token.AND {
			x = u.X
		}
	}
	if x == nil {
		in.unsupported(call, "errors.As with a target that is not written &x")
	}
	err := in.evalTo(call.Args[0], sc, errorType)
	set, t := in.place(x, sc), in.typeOf(x)
	if !isInterface(t) && !types.Implements(t, errorType.Underlying().(*types.Interface)) {
		in.runtimeErr(call, "errors: *target must be interface or implement error")
	}
	for ; !isNilValue(err); err = in.unwrap(call, err, true) {
		in.tick(call)
		if in.holds(err, t) {
			set(as(err, t), t)
			return true
		}
		if in.errorMethod(call, err, "As", types.Universe.Lookup("any").Type(), types.Typ[types.Bool]) != nil {
			in.unsupported(call, "an error with an As method")
		}
	}
	return false
}

// panicMessage is what a panic with the value v says.
func (in *Interp) panicMessage(call *ast.CallExpr, v Value) (msg string) {
	switch x := v.(type) {
	case *ErrorObj:
		return x.Msg
	case IfaceVal:
		if s, ok := x.Val.(string); ok && types.Identical(x.T.Type, types.Typ[types.String]) {
			return s
		}
		if m := in.errorMethod(call, v, "Error", nil, types.Typ[types.String]); m != nil {
			defer func() {
				if recover() != nil { // the panic counts, whatever its text
					msg = Format(v)
				}
			}()
			return in.invoke(call, m, nil).(string)
		}
	}
	return Format(v)
}

// PanickedWith reports whether a call panicked with the error that the
// variable numbered idx holds, or one that wraps it.
func (in *Interp) PanickedWith(r *Refusal, idx int) (is bool, err error) {
	defer catch(&err)
	in.globals, in.cur, in.steps = r.globals, nil, 0
	return in.errorIs(r.call, r.Value, r.globals[idx]), nil
}
