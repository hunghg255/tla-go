package interp

import (
	"fmt"
	"go/ast"
	"go/types"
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
)

// callable is a resolved function: what a call or a defer will run.
type callable struct {
	kind callKind
	decl *ast.FuncDecl
	recv Value
	name string // library or builtin name
}

// resolve finds what a call expression calls, evaluating its receiver.
func (in *Interp) resolve(call *ast.CallExpr, sc *Scope) *callable {
	fun := ast.Unparen(call.Fun)
	if ix, ok := fun.(*ast.IndexExpr); ok { // explicit instantiation f[int](x)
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
			if decl := in.m.Funcs[obj]; decl != nil {
				return &callable{kind: callUser, decl: decl}
			}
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
		sel := in.m.Info.Selections[f]
		if sel == nil || sel.Kind() != types.MethodVal {
			in.unsupported(call, "calling %s", f.Sel.Name)
		}
		method := sel.Obj().(*types.Func)
		recvType := sel.Recv()
		if p, ok := recvType.(*types.Pointer); ok {
			recvType = p.Elem()
		}
		if model.IsMutex(recvType) {
			mu, ok := in.eval(f.X, sc).(*MutexObj)
			if !ok {
				if p, isPtr := in.eval(f.X, sc).(PtrVal); isPtr && p.Target == nil {
					in.runtimeErr(call, "invalid memory address or nil pointer dereference")
				}
				in.unsupported(call, "this mutex")
			}
			switch method.Name() {
			case "Lock":
				return &callable{kind: callMutexLock, recv: mu}
			case "Unlock":
				return &callable{kind: callMutexUnlock, recv: mu}
			case "TryLock":
				return &callable{kind: callMutexTryLock, recv: mu}
			}
		}
		decl := in.m.Funcs[method]
		if decl == nil {
			if method.Name() == "Error" {
				return &callable{kind: callErrorMethod, recv: in.eval(f.X, sc)}
			}
			in.unsupported(call, "the method %s", method.FullName())
		}
		// Walk embedded fields to the receiver, then take its address or copy it.
		recv := in.eval(f.X, sc)
		idx := sel.Index()
		for _, i := range idx[:len(idx)-1] {
			recv = in.field(call, recv, i)
		}
		_, wantPtr := method.Type().(*types.Signature).Recv().Type().(*types.Pointer)
		switch r := recv.(type) {
		case *StructVal:
			if wantPtr {
				recv = PtrVal{Target: r}
			} else {
				recv = copyValue(r)
			}
		case PtrVal:
			if !wantPtr {
				if r.Target == nil {
					in.runtimeErr(call, "invalid memory address or nil pointer dereference")
				}
				recv = copyValue(r.Target)
			}
		default:
			recv = copyValue(recv)
		}
		return &callable{kind: callUser, decl: decl, recv: recv}
	}
	in.unsupported(call, "calling a function value")
	return nil
}

// args evaluates a call's arguments, spreading f(g()) where g has several results.
func (in *Interp) args(call *ast.CallExpr, sc *Scope) []Value {
	if len(call.Args) == 1 {
		if t, ok := in.evalMulti(call.Args[0], sc).(Tuple); ok {
			return t
		}
	}
	out := make([]Value, len(call.Args))
	for i, a := range call.Args {
		out[i] = copyValue(in.eval(a, sc))
	}
	return out
}

func (in *Interp) call(call *ast.CallExpr, sc *Scope) Value {
	if tv, ok := in.m.Info.Types[call.Fun]; ok && tv.IsType() {
		return in.convert(call, in.eval(call.Args[0], sc), tv.Type)
	}
	fn := in.resolve(call, sc)
	switch fn.kind {
	case callBuiltin:
		return in.builtin(call, fn.name, sc)
	case callLib:
		switch fn.name {
		case "tla.Yield":
			in.unsupported(call, "tla.Yield can only be a statement of its own in an action, not inside a helper function or a rule")
		case "tla.Old":
			if in.old == nil {
				in.unsupported(call, "tla.Old outside a //tla:always rule")
			}
			cur := in.globals
			in.globals = in.old
			v := in.eval(call.Args[0], sc)
			in.globals = cur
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
			in.runtimeErr(call, "fatal error: sync: unlock of unlocked mutex")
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
		return in.library(call, fn.name, args)
	case callBuiltin:
		in.unsupported(call, "deferring the builtin %s", fn.name)
	}
	return nil
}

// newCallTask makes the frames for calling decl.
func (in *Interp) newCallTask(decl *ast.FuncDecl, recv Value, args []Value, at ast.Node) *Task {
	sig := in.m.Info.Defs[decl.Name].Type().(*types.Signature)
	sc := &Scope{}
	if decl.Recv != nil && len(decl.Recv.List) > 0 && len(decl.Recv.List[0].Names) > 0 {
		sc.define(decl.Recv.List[0].Names[0].Name, recv)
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
	return &Task{Frames: []*Frame{{Kind: frameFunc, Node: decl, Scopes: []*Scope{sc}}}}
}

func (in *Interp) callUser(call ast.Node, decl *ast.FuncDecl, recv Value, args []Value) Value {
	if decl.Body == nil {
		in.unsupported(call, "the function %s has no body", decl.Name.Name)
	}
	t := in.newCallTask(decl, recv, args, call)
	status, results := in.run(t, true)
	if status != statusDone {
		in.unsupported(call, "%s waits (tla.Yield or a mutex), but only an action's own statements may wait", decl.Name.Name)
	}
	if len(results) == 1 {
		return results[0]
	}
	return results
}

// CallRule evaluates a rule function (no parameters) in the given globals.
func (in *Interp) CallRule(decl *ast.FuncDecl, globals, old []Value) (v Value, err error) {
	defer catch(&err)
	in.globals = globals
	in.old = old
	defer func() { in.old = nil }()
	in.steps = 0
	return in.callUser(decl, decl, nil, nil), nil
}

func (in *Interp) convert(at ast.Node, v Value, t types.Type) Value {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		info := u.Info()
		switch x := v.(type) {
		case int64:
			switch {
			case info&types.IsString != 0:
				return string(rune(x))
			case info&types.IsFloat != 0:
				return float64(x)
			case info&types.IsInteger != 0:
				return wrap(x, t)
			}
		case float64:
			switch {
			case info&types.IsInteger != 0:
				return wrap(int64(x), t)
			case info&types.IsFloat != 0:
				return x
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

func growCap(old, needed int) int {
	c := old * 2
	if old >= 256 {
		c = old + (old+3*256)/4
	}
	if c < needed {
		c = needed
	}
	return c
}

func appendValues(s SliceVal, vals []Value) SliceVal {
	if len(vals) == 0 {
		return s
	}
	if s.Arr != nil && s.Len+len(vals) <= s.Cap {
		for i, v := range vals {
			s.Arr.Elems[s.Off+s.Len+i] = v
		}
		s.Len += len(vals)
		return s
	}
	n := s.Len + len(vals)
	c := growCap(s.Cap, n)
	elems := make([]Value, c)
	copy(elems, s.elems())
	copy(elems[s.Len:], vals)
	for i := n; i < c; i++ {
		elems[i] = nil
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
				for _, v := range more.elems() {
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
					v = copyValue(in.eval(a, sc))
				}
				vals = append(vals, v)
			}
		}
		// fill the zero tail lazily created by growCap
		out := appendValues(s, vals)
		et := in.typeOf(call).Underlying().(*types.Slice).Elem()
		for i := out.Off + out.Len; i < len(out.Arr.Elems); i++ {
			if out.Arr.Elems[i] == nil {
				out.Arr.Elems[i] = in.Zero(et, call)
			}
		}
		return out
	case "delete":
		m, _ := in.eval(call.Args[0], sc).(*MapObj)
		if m != nil {
			delete(m.Entries, keyString(in.eval(call.Args[1], sc)))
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
				v.Arr.Elems[v.Off+i] = in.Zero(et, call)
			}
		}
		return Tuple{}
	case "make":
		t := in.m.Info.Types[call.Args[0]].Type
		switch u := t.Underlying().(type) {
		case *types.Map:
			return newMap()
		case *types.Slice:
			n := 0
			if len(call.Args) > 1 {
				n = int(in.evalInt(call.Args[1], sc))
			}
			c := n
			if len(call.Args) > 2 {
				c = int(in.evalInt(call.Args[2], sc))
			}
			if n < 0 || c < n {
				in.runtimeErr(call, "makeslice: len out of range")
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
		if sv, ok := in.Zero(t, call).(*StructVal); ok {
			return PtrVal{Target: sv}
		}
		in.unsupported(call, "new(%s): pointers to values other than structs", t)
	case "copy":
		dst, _ := in.eval(call.Args[0], sc).(SliceVal)
		var src []Value
		switch s := in.eval(call.Args[1], sc).(type) {
		case SliceVal:
			src = append([]Value(nil), s.elems()...)
		case string:
			for i := 0; i < len(s); i++ {
				src = append(src, int64(s[i]))
			}
		}
		n := min(dst.Len, len(src))
		for i := 0; i < n; i++ {
			dst.Arr.Elems[dst.Off+i] = copyValue(src[i])
		}
		return int64(n)
	case "min", "max":
		best := in.eval(call.Args[0], sc)
		for _, a := range call.Args[1:] {
			v := in.eval(a, sc)
			c := compareValues(v, best)
			if (name == "min" && c < 0) || (name == "max" && c > 0) {
				best = v
			}
		}
		return best
	case "panic":
		v := in.eval(call.Args[0], sc)
		msg := Format(v)
		if s, ok := v.(string); ok {
			msg = s
		} else if e, ok := v.(*ErrorObj); ok && e != nil {
			msg = e.Msg
		}
		panic(&Refusal{Pos: in.m.Pos(call.Pos()), Msg: msg, Value: v})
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

func strArg(v Value) string { s, _ := v.(string); return s }

func sliceOfStrings(ss []string) SliceVal {
	elems := make([]Value, len(ss))
	for i, s := range ss {
		elems[i] = s
	}
	return SliceVal{Arr: &ArrayObj{Elems: elems}, Len: len(elems), Cap: len(elems)}
}

func (in *Interp) library(call *ast.CallExpr, name string, a []Value) Value {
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
			in.runtimeErr(call, "strings: negative Repeat count")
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
	case "strconv.Itoa":
		return strconv.Itoa(int(a[0].(int64)))
	case "strconv.FormatInt":
		return strconv.FormatInt(a[0].(int64), int(a[1].(int64)))
	case "strconv.Quote":
		return strconv.Quote(s(0))
	case "strconv.Atoi":
		n, err := strconv.Atoi(s(0))
		if err != nil {
			return Tuple{int64(0), &ErrorObj{Msg: err.Error()}}
		}
		return Tuple{int64(n), Nil{}}
	case "errors.New":
		return &ErrorObj{Msg: s(0)}
	case "errors.Is":
		return ErrorIs(a[0], a[1])
	case "errors.Unwrap":
		if e, ok := a[0].(*ErrorObj); ok && e != nil && e.Wrap != nil {
			return e.Wrap
		}
		return Nil{}
	case "fmt.Sprintf":
		return in.sprintf(call, s(0), a[1:])
	case "fmt.Sprint":
		var b strings.Builder
		for i, v := range a {
			_, isStr := v.(string)
			_, prevStr := Value(nil), true
			if i > 0 {
				_, prevStr = a[i-1].(string)
			}
			if i > 0 && !isStr && !prevStr {
				b.WriteString(" ")
			}
			b.WriteString(plain(v))
		}
		return b.String()
	case "fmt.Sprintln":
		parts := make([]string, len(a))
		for i, v := range a {
			parts[i] = plain(v)
		}
		return strings.Join(parts, " ") + "\n"
	case "fmt.Errorf":
		e := &ErrorObj{Msg: in.sprintf(call, s(0), a[1:])}
		if strings.Contains(s(0), "%w") {
			verbs := 0
			format := s(0)
			for i := 0; i < len(format)-1; i++ {
				if format[i] == '%' {
					if format[i+1] == '%' {
						i++
						continue
					}
					j := i + 1
					for j < len(format) && strings.ContainsRune("+-# 0123456789.", rune(format[j])) {
						j++
					}
					if j < len(format) && format[j] == 'w' && verbs+1 < len(a) {
						e.Wrap = a[verbs+1]
					}
					verbs++
				}
			}
		}
		return e
	case "fmt.Println", "fmt.Printf", "fmt.Print":
		return Tuple{}
	case "slices.Contains":
		for _, e := range a[0].(SliceVal).elems() {
			if equalValues(e, a[1]) {
				return true
			}
		}
		return false
	case "slices.Index":
		for i, e := range a[0].(SliceVal).elems() {
			if equalValues(e, a[1]) {
				return int64(i)
			}
		}
		return int64(-1)
	case "slices.Sort", "sort.Ints", "sort.Strings":
		elems := a[0].(SliceVal).elems()
		sort.SliceStable(elems, func(i, j int) bool { return compareValues(elems[i], elems[j]) < 0 })
		return Tuple{}
	case "slices.Reverse":
		elems := a[0].(SliceVal).elems()
		for i, j := 0, len(elems)-1; i < j; i, j = i+1, j-1 {
			elems[i], elems[j] = elems[j], elems[i]
		}
		return Tuple{}
	case "slices.Max", "slices.Min":
		elems := a[0].(SliceVal).elems()
		if len(elems) == 0 {
			in.runtimeErr(call, "%s: empty list", name)
		}
		best := elems[0]
		for _, e := range elems[1:] {
			c := compareValues(e, best)
			if (name == "slices.Min" && c < 0) || (name == "slices.Max" && c > 0) {
				best = e
			}
		}
		return best
	}
	in.unsupported(call, "the library function %s", name)
	return nil
}

// plain formats a value as fmt's %v would.
func plain(v Value) string {
	switch v := v.(type) {
	case string:
		return v
	case *ErrorObj:
		if v == nil {
			return "<nil>"
		}
		return v.Msg
	case Nil:
		return "<nil>"
	case int64:
		return strconv.FormatInt(v, 10)
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64)
	case SliceVal:
		parts := make([]string, 0, v.Len)
		for _, e := range v.elems() {
			parts = append(parts, plain(e))
		}
		return "[" + strings.Join(parts, " ") + "]"
	case *StructVal:
		parts := make([]string, len(v.Fields))
		for i, f := range v.Fields {
			parts[i] = plain(f)
		}
		return "{" + strings.Join(parts, " ") + "}"
	case *MapObj:
		var parts []string
		for _, e := range v.SortedEntries() {
			parts = append(parts, plain(e.Key)+":"+plain(e.Val))
		}
		return "map[" + strings.Join(parts, " ") + "]"
	}
	return Format(v)
}

func (in *Interp) sprintf(call *ast.CallExpr, format string, args []Value) string {
	var b strings.Builder
	ai := 0
	for i := 0; i < len(format); i++ {
		c := format[i]
		if c != '%' {
			b.WriteByte(c)
			continue
		}
		j := i + 1
		for j < len(format) && strings.ContainsRune("+-# 0123456789.", rune(format[j])) {
			j++
		}
		if j >= len(format) {
			b.WriteString(format[i:])
			break
		}
		verb := format[j]
		flags := format[i+1 : j]
		i = j
		if verb == '%' {
			b.WriteByte('%')
			continue
		}
		if ai >= len(args) {
			fmt.Fprintf(&b, "%%!%c(MISSING)", verb)
			continue
		}
		v := args[ai]
		ai++
		spec := "%" + flags + string(verb)
		switch verb {
		case 'v', 's', 'w':
			if verb == 'w' {
				spec = "%" + flags + "v"
			}
			fmt.Fprintf(&b, spec, plain(v))
		case 'q':
			fmt.Fprintf(&b, spec, plain(v))
		case 'd', 'x', 'X', 'o', 'b', 'c', 'U':
			if n, ok := v.(int64); ok {
				fmt.Fprintf(&b, spec, n)
			} else {
				fmt.Fprintf(&b, "%%!%c(%s)", verb, plain(v))
			}
		case 'f', 'g', 'e':
			if f, ok := v.(float64); ok {
				fmt.Fprintf(&b, spec, f)
			} else {
				fmt.Fprintf(&b, "%%!%c(%s)", verb, plain(v))
			}
		case 't':
			fmt.Fprintf(&b, spec, v)
		case 'T':
			b.WriteString("?")
		default:
			in.unsupported(call, "the format verb %%%c", verb)
		}
	}
	return b.String()
}

// ErrorIs is errors.Is on two values.
func ErrorIs(err, target Value) bool {
	for cur := err; !isNilValue(cur); {
		if equalValues(cur, target) {
			return true
		}
		e, ok := cur.(*ErrorObj)
		if !ok {
			break
		}
		cur = e.Wrap
	}
	return isNilValue(err) && isNilValue(target)
}
