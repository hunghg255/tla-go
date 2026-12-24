package interp

import (
	"errors"
	"fmt"
	"go/ast"
	"go/types"
	"math"
	"reflect"
	"regexp"
	"strings"
	"time"
	"unsafe"

	"github.com/hunghg255/tla-go/internal/model"
)

// What package fmt prints depends on the type of a value, not only on the
// value: its String method, its size, whether it is a pointer inside a
// struct. So the arguments of a fmt call are turned into real Go values,
// and fmt itself prints them.

// argTypes returns the types of a call's evaluated arguments.
func (in *Interp) argTypes(call *ast.CallExpr, n int) []types.Type {
	if call.Ellipsis.IsValid() {
		in.unsupported(call, "passing a slice as fmt's arguments")
	}
	var out []types.Type
	for _, a := range call.Args {
		if tup, ok := in.typeOf(a).(*types.Tuple); ok {
			for i := 0; i < tup.Len(); i++ {
				out = append(out, tup.At(i).Type())
			}
			continue
		}
		out = append(out, in.typeOf(a))
	}
	if len(out) != n {
		in.unsupported(call, "the arguments of this fmt call")
	}
	return out
}

// goValues turns arguments into the values fmt gets.
type goValues struct {
	in     *Interp
	at     ast.Node
	failed any  // a panic of a String method, which fmt would swallow
	named  bool // a type whose name fmt may print has lost it
}

func (in *Interp) sprintf(call *ast.CallExpr, format string, args []Value, ts []types.Type) string {
	g := &goValues{in: in, at: call}
	eachVerb(format, func(flags string, verb byte, _ int) {
		if verb == 'T' || verb == 'p' || verb == 'v' && strings.Contains(flags, "#") {
			in.unsupported(call, "the format verb %%%s%c", flags, verb)
		}
	})
	vals := make([]any, len(args))
	for i := range args {
		vals[i] = g.arg(args[i], ts[i])
	}
	out := fmt.Sprintf(format, vals...)
	g.check(out)
	return out
}

func (in *Interp) sprint(call *ast.CallExpr, args []Value, ts []types.Type, line bool) string {
	g := &goValues{in: in, at: call}
	var b strings.Builder
	wasString := true
	for i := range args {
		// Sprint puts a space between two operands when neither is a string
		isString := basicInfo(ts[i])&types.IsString != 0
		if i > 0 && (line || !isString && !wasString) {
			b.WriteString(" ")
		}
		wasString = isString
		b.WriteString(fmt.Sprint(g.arg(args[i], ts[i])))
	}
	if line {
		b.WriteString("\n")
	}
	g.check("")
	return b.String()
}

func (g *goValues) check(out string) {
	if g.failed != nil {
		if r, ok := g.failed.(*Unsupported); ok {
			panic(r)
		}
		g.in.unsupported(g.at, "a String or Error method that panics inside fmt")
	}
	if g.named && badVerb.MatchString(out) {
		g.in.unsupported(g.at, "a format verb that does not fit its argument")
	}
}

// badVerb is how fmt complains about an argument, naming its type.
var badVerb = regexp.MustCompile(`%!([^(]?\([^M])`)

// eachVerb calls f with every verb of a format, but %%, and the number of
// the argument it takes (-1 when the format picks its arguments itself).
func eachVerb(format string, f func(flags string, verb byte, arg int)) {
	arg, own := 0, strings.Contains(format, "[")
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			continue
		}
		j := i + 1
		for j < len(format) && strings.IndexByte("+-# 0123456789.*[]", format[j]) >= 0 {
			if format[j] == '*' {
				arg++
			}
			j++
		}
		if j == len(format) {
			return
		}
		if format[j] != '%' {
			n := arg
			if own {
				n = -1
			}
			f(format[i+1:j], format[j], n)
			arg++
		}
		i = j
	}
}

// errorf is fmt.Errorf.
func (in *Interp) errorf(call *ast.CallExpr, format string, args []Value, ts []types.Type) Value {
	e := &ErrorObj{}
	plain := []byte(format)
	pos := 0
	eachVerb(format, func(flags string, verb byte, arg int) {
		pos += strings.Index(format[pos:], "%"+flags+string(verb)) + len(flags) + 1
		if verb != 'w' {
			return
		}
		if arg < 0 {
			in.unsupported(call, "%%w in a format that picks its arguments")
		}
		if arg >= len(args) {
			return
		}
		if w, ok := args[arg].(*ErrorObj); ok && w != nil {
			if e.Wrap != nil {
				in.unsupported(call, "fmt.Errorf with several %%w")
			}
			e.Wrap = w
			plain[pos] = 'v' // what Errorf prints for an error
		}
	})
	e.Msg = in.sprintf(call, string(plain), args, ts)
	return e
}

// arg is one operand of fmt.
func (g *goValues) arg(v Value, t types.Type) any {
	if isNilValue(v) && (types.IsInterface(t) || t == types.Typ[types.UntypedNil]) {
		return nil
	}
	if e, ok := v.(*ErrorObj); ok {
		return errors.New(e.Msg)
	}
	// A pointer to a struct prints as &{...}, but only here, at the top.
	if p, ok := v.(PtrVal); ok && p.Target != nil && fmtMethodOf(t) == nil {
		s := reflect.New(g.typ(p.Target.Type, true))
		g.fill(s.Elem(), p.Target, p.Target.Type, true)
		return s.Interface()
	}
	out := reflect.New(g.typ(t, true)).Elem()
	g.fill(out, v, t, true)
	return out.Interface()
}

// fmtMethodOf returns the Error or String method fmt calls on a value of
// type t, or nil.
func fmtMethodOf(t types.Type) *types.Func {
	if n, ok := types.Unalias(t).(*types.Named); ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "time" {
		return nil // the real type is used
	}
	if types.IsInterface(t) {
		return nil
	}
	set := types.NewMethodSet(t)
	for _, name := range []string{"Error", "String"} {
		if s := set.Lookup(nil, name); s != nil {
			f := s.Obj().(*types.Func)
			sig := f.Type().(*types.Signature)
			if sig.Params().Len() == 0 && sig.Results().Len() == 1 && types.Identical(sig.Results().At(0).Type(), types.Typ[types.String]) {
				return f
			}
		}
	}
	return nil
}

// withMethod is a value whose type has a String or Error method. Its
// first fields order it among map keys, as fmt orders the real ones.
type withMethod struct {
	I int64
	U uint64
	S string
	f *methodCall
}

type methodCall struct {
	g   *goValues
	m   *types.Func
	v   Value
	raw any
}

func (w withMethod) Format(s fmt.State, verb rune) {
	if w.f == nil {
		return
	}
	spec := fmt.FormatString(s, verb)
	if !strings.ContainsRune("vsxXq", verb) {
		fmt.Fprintf(s, spec, w.f.raw)
		return
	}
	defer func() {
		if r := recover(); r != nil {
			w.f.g.failed = r
		}
	}()
	g := w.f.g
	decl := g.in.m.Funcs[w.f.m]
	if decl == nil {
		g.in.unsupported(g.at, "the method %s of a value printed by fmt", w.f.m.Name())
	}
	fmt.Fprintf(s, spec, g.in.callUser(g.at, decl, copyValue(w.f.v), nil))
}

var (
	reflectError  = reflect.TypeOf((*error)(nil)).Elem()
	reflectMethod = reflect.TypeOf(withMethod{})
)

var basicTypes = map[types.BasicKind]reflect.Type{
	types.Bool: reflect.TypeOf(false), types.String: reflect.TypeOf(""),
	types.Int: reflect.TypeOf(int(0)), types.Int8: reflect.TypeOf(int8(0)), types.Int16: reflect.TypeOf(int16(0)),
	types.Int32: reflect.TypeOf(int32(0)), types.Int64: reflect.TypeOf(int64(0)),
	types.Uint: reflect.TypeOf(uint(0)), types.Uint8: reflect.TypeOf(uint8(0)), types.Uint16: reflect.TypeOf(uint16(0)),
	types.Uint32: reflect.TypeOf(uint32(0)), types.Uint64: reflect.TypeOf(uint64(0)), types.Uintptr: reflect.TypeOf(uintptr(0)),
	types.Float32: reflect.TypeOf(float32(0)), types.Float64: reflect.TypeOf(float64(0)),
}

// typ is the Go type a value of type t is built as. methods says whether
// fmt can call t's methods: it can't below an unexported field.
func (g *goValues) typ(t types.Type, methods bool) reflect.Type {
	if model.IsTime(t) {
		return reflect.TypeOf(time.Time{})
	}
	if n, ok := types.Unalias(t).(*types.Named); ok {
		if n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "time" && n.Obj().Name() == "Duration" {
			return reflect.TypeOf(time.Duration(0))
		}
		if n.Obj().Pkg() != nil {
			g.named = true
		}
	}
	if methods && fmtMethodOf(t) != nil {
		return reflectMethod
	}
	if syncName(t) != "" {
		g.in.unsupported(g.at, "printing a lock or a WaitGroup with fmt")
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		if rt := basicTypes[types.Default(u).(*types.Basic).Kind()]; rt != nil {
			return rt
		}
	case *types.Slice:
		return reflect.SliceOf(g.typ(u.Elem(), methods))
	case *types.Array:
		return reflect.ArrayOf(int(u.Len()), g.typ(u.Elem(), methods))
	case *types.Map:
		return reflect.MapOf(g.typ(u.Key(), methods), g.typ(u.Elem(), methods))
	case *types.Struct:
		fields := make([]reflect.StructField, u.NumFields())
		for i := range fields {
			f := u.Field(i)
			fields[i] = reflect.StructField{Name: f.Name(), Type: g.typ(f.Type(), methods && f.Exported())}
			if !f.Exported() {
				fields[i].PkgPath = "main"
			}
		}
		return reflect.StructOf(fields)
	case *types.Pointer:
		return reflect.TypeOf((*int)(nil)) // only nil gets this far
	case *types.Signature:
		return reflect.TypeOf((func())(nil))
	case *types.Chan:
		return reflect.TypeOf((chan int)(nil))
	case *types.Interface:
		return reflectError
	}
	g.in.unsupported(g.at, "printing a %s with fmt", t)
	return nil
}

func (g *goValues) fill(out reflect.Value, v Value, t types.Type, methods bool) {
	if out.Type() == reflectMethod {
		w := withMethod{f: &methodCall{g: g, m: fmtMethodOf(t), v: v}}
		switch v := v.(type) {
		case int64:
			w.I = v
		case uint64:
			w.U = v
		case string:
			w.S = v
		}
		if p, ok := v.(PtrVal); ok && p.Target == nil {
			g.in.unsupported(g.at, "printing a nil pointer that has a String or Error method")
		}
		if _, ok := v.(PtrVal); !ok {
			raw := reflect.New(g.typ(t, false)).Elem()
			g.fill(raw, v, t, false)
			w.f.raw = raw.Interface()
		}
		out.Set(reflect.ValueOf(w))
		return
	}
	switch v := v.(type) {
	case int64:
		if out.CanInt() {
			out.SetInt(v)
		} else {
			out.SetUint(uint64(v))
		}
	case uint64:
		out.SetUint(v)
	case float64:
		out.SetFloat(v)
	case bool:
		out.SetBool(v)
	case string:
		out.SetString(v)
	case TimeVal:
		out.Set(reflect.ValueOf(v.T))
	case SliceVal:
		if v.Arr == nil {
			return
		}
		et := t.Underlying().(*types.Slice).Elem()
		out.Set(reflect.MakeSlice(out.Type(), v.Len, v.Len))
		for i, e := range v.elems() {
			g.fill(out.Index(i), e, et, methods)
		}
	case *ArrayVal:
		et := t.Underlying().(*types.Array).Elem()
		for i, e := range v.Elems {
			g.fill(out.Index(i), e, et, methods)
		}
	case *MapObj:
		if v == nil {
			return
		}
		mt := t.Underlying().(*types.Map)
		if out.Type().Key() == reflectMethod && basicInfo(mt.Key()) == 0 {
			g.in.unsupported(g.at, "printing a map whose keys have a String method and are not numbers or strings")
		}
		if len(v.Entries) > 1 {
			for _, e := range v.Entries {
				if holdsPointer(e.Key) {
					g.in.unsupported(g.at, "printing a map whose keys hold pointers or errors: fmt orders them by address")
				}
			}
		}
		out.Set(reflect.MakeMap(out.Type()))
		for _, e := range v.Entries {
			k, x := reflect.New(out.Type().Key()).Elem(), reflect.New(out.Type().Elem()).Elem()
			g.fill(k, e.Key, mt.Key(), methods)
			g.fill(x, e.Val, mt.Elem(), methods)
			out.SetMapIndex(k, x)
		}
	case *StructVal:
		st := t.Underlying().(*types.Struct)
		for i, f := range v.Fields {
			field := out.Field(i)
			if !field.CanSet() { // unexported
				field = reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem()
			}
			g.fill(field, f, st.Field(i).Type(), methods && st.Field(i).Exported())
		}
	case *ErrorObj:
		if v == nil {
			return
		}
		if !methods {
			g.in.unsupported(g.at, "printing an error in an unexported field: fmt prints its address")
		}
		out.Set(reflect.ValueOf(errors.New(v.Msg)))
	default:
		if !isNilValue(v) {
			g.in.unsupported(g.at, "printing %s here: fmt prints an address", Format(v))
		}
	}
}

// uintValue is an unsigned 64-bit result: an int64 where it fits, as all
// integers are kept, else a uint64.
func uintValue(u uint64) Value {
	if u <= math.MaxInt64 {
		return int64(u)
	}
	return u
}

// intBits returns the 64 bits of an integer.
func intBits(v Value) (int64, bool) {
	switch v := v.(type) {
	case int64:
		return v, true
	case uint64:
		return int64(v), true
	}
	return 0, false
}
