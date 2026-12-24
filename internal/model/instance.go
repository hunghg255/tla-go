package model

import (
	"fmt"
	"go/ast"
	"go/types"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// A generic function runs as a copy of its declaration for the types it is
// called with. The copy has nodes of its own, and m.Info knows them with the
// type arguments in place of the type parameters, so whatever reads the
// model sees an ordinary function.

// Selection is what a selector x.f means: a types.Selection, or one made
// for a copy of a generic function.
type Selection interface {
	Kind() types.SelectionKind
	Recv() types.Type
	Obj() types.Object
	Index() []int
}

type selection struct {
	kind  types.SelectionKind
	recv  types.Type
	obj   types.Object
	index []int
}

func (s *selection) Kind() types.SelectionKind { return s.kind }
func (s *selection) Recv() types.Type          { return s.recv }
func (s *selection) Obj() types.Object         { return s.obj }
func (s *selection) Index() []int              { return s.index }

// FuncDecl returns the declaration that calling fn runs, or nil if the model
// does not declare fn. targs are the type arguments of a generic function; a
// method takes those of its receiver.
func (m *Model) FuncDecl(fn *types.Func, targs *types.TypeList) *ast.FuncDecl {
	decl := m.Funcs[fn.Origin()]
	if decl == nil {
		return nil
	}
	sig := fn.Origin().Type().(*types.Signature)
	params := sig.TypeParams()
	if recv := fn.Type().(*types.Signature).Recv(); recv != nil {
		params = sig.RecvTypeParams()
		t := types.Unalias(recv.Type())
		if p, ok := t.(*types.Pointer); ok {
			t = types.Unalias(p.Elem())
		}
		if named, ok := t.(*types.Named); ok {
			targs = named.TypeArgs()
		}
	}
	if params.Len() == 0 || targs.Len() != params.Len() {
		return decl
	}
	key := strconv.Itoa(m.NodeIDs[decl])
	for i := 0; i < targs.Len(); i++ {
		key += "," + m.TypeKey(targs.At(i))
	}
	if inst := m.instances[key]; inst != nil {
		return inst
	}
	s := &subst{m: m, decl: decl, key: key, args: map[*types.TypeParam]types.Type{}, locals: map[*types.TypeName]*types.Named{}, vars: map[*types.Var]*types.Var{}}
	for i := 0; i < targs.Len(); i++ {
		s.args[params.At(i)] = targs.At(i)
	}
	var names []string
	for i := 0; i < targs.Len(); i++ {
		names = append(names, TypeName(targs.At(i)))
	}
	s.argNames = "[" + strings.Join(names, ",") + "]"
	inst := s.instance(sig)
	m.instances[key] = inst
	return inst
}

// Wrapped reports whether the compiler wraps e, a function or a method of a
// generic type used as a value, in a function literal. It does where the
// type arguments come from the type parameters of the function around it.
func (m *Model) Wrapped(e ast.Expr) bool { return m.wrapped[e] }

// IsInstance reports whether n is in a copy of a generic function.
func (m *Model) IsInstance(n ast.Node) bool { return m.NodeIDs[n] >= m.sourceNodes }

type subst struct {
	m    *Model
	decl *ast.FuncDecl
	key  string
	// how Go names the types the function declares: L[int]
	argNames string
	args     map[*types.TypeParam]types.Type
	locals   map[*types.TypeName]*types.Named // the copies of the types the function declares
	vars     map[*types.Var]*types.Var
}

func (s *subst) instance(sig *types.Signature) *ast.FuncDecl {
	info := s.m.Info
	nodes := map[ast.Node]ast.Node{}
	inst := cloneNode(reflect.ValueOf(s.decl), nodes).Interface().(*ast.FuncDecl)
	for old, n := range nodes {
		if e, ok := old.(ast.Expr); ok {
			if tv, ok := info.Types[e]; ok {
				if tv.Type != nil {
					tv.Type = s.typ(tv.Type)
				}
				info.Types[n.(ast.Expr)] = tv
			}
		}
		if obj := info.Implicits[old]; obj != nil {
			info.Implicits[n] = s.object(obj)
		}
		switch old := old.(type) {
		case *ast.Ident:
			id := n.(*ast.Ident)
			if obj, ok := info.Defs[old]; ok {
				info.Defs[id] = s.object(obj)
			}
			if obj, ok := info.Uses[old]; ok {
				info.Uses[id] = s.object(obj)
			}
			if in, ok := info.Instances[old]; ok {
				args := make([]types.Type, in.TypeArgs.Len())
				for i := range args {
					args[i] = s.typ(in.TypeArgs.At(i))
					if args[i] != in.TypeArgs.At(i) {
						s.m.wrapped[id] = true
					}
				}
				info.Instances[id] = types.Instance{TypeArgs: s.typeList(args), Type: s.typ(in.Type)}
			}
		case *ast.SelectorExpr:
			if sel, ok := s.m.Selections[old]; ok {
				made := s.selection(sel)
				s.m.Selections[n.(*ast.SelectorExpr)] = made
				_, param := sel.Recv().(*types.TypeParam)
				if made != sel && (param || !types.IsInterface(made.Recv())) {
					s.m.wrapped[n.(ast.Expr)] = true
				}
			}
		}
	}
	name := s.decl.Name
	info.Defs[inst.Name] = types.NewFunc(name.Pos(), s.m.Pkg, name.Name, s.signature(sig, sig.Recv()))
	ast.Inspect(inst, func(n ast.Node) bool {
		if n != nil {
			s.m.NodeIDs[n] = len(s.m.Nodes)
			s.m.Nodes = append(s.m.Nodes, n)
		}
		return true
	})
	if f, ok := s.m.GoFairness[s.decl]; ok {
		s.m.GoFairness[inst] = f
	}
	return inst
}

// typeList makes a types.TypeList, which only package types can: the type
// arguments of a type made for it have it.
func (s *subst) typeList(args []types.Type) *types.TypeList {
	params := make([]*types.TypeParam, len(args))
	for i := range params {
		params[i] = types.NewTypeParam(types.NewTypeName(0, nil, "P", nil), types.Universe.Lookup("any").Type())
	}
	generic := types.NewNamed(types.NewTypeName(0, nil, "_", nil), types.NewStruct(nil, nil), nil)
	generic.SetTypeParams(params)
	t, _ := types.Instantiate(nil, generic, args, false)
	return t.(*types.Named).TypeArgs()
}

var (
	astObject  = reflect.TypeOf((*ast.Object)(nil))
	astScope   = reflect.TypeOf((*ast.Scope)(nil))
	astComment = reflect.TypeOf((*ast.CommentGroup)(nil))
)

// cloneNode copies a syntax tree, and says which node became which.
func cloneNode(v reflect.Value, nodes map[ast.Node]ast.Node) reflect.Value {
	switch v.Kind() {
	case reflect.Interface:
		if v.IsNil() {
			return v
		}
		return cloneNode(v.Elem(), nodes)
	case reflect.Slice:
		if v.IsNil() {
			return v
		}
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := 0; i < v.Len(); i++ {
			out.Index(i).Set(cloneNode(v.Index(i), nodes))
		}
		return out
	case reflect.Pointer:
		if t := v.Type(); v.IsNil() || t == astObject || t == astScope || t == astComment {
			return reflect.Zero(t)
		}
		out := reflect.New(v.Type().Elem())
		for i := 0; i < v.Elem().NumField(); i++ {
			out.Elem().Field(i).Set(cloneNode(v.Elem().Field(i), nodes))
		}
		if n, ok := v.Interface().(ast.Node); ok {
			nodes[n] = out.Interface().(ast.Node)
		}
		return out
	}
	return v
}

func (s *subst) object(obj types.Object) types.Object {
	v, ok := obj.(*types.Var)
	if !ok {
		return obj
	}
	if done := s.vars[v]; done != nil {
		return done
	}
	out := v
	if t := s.typ(v.Type()); t != v.Type() {
		if v.IsField() {
			out = types.NewField(v.Pos(), v.Pkg(), v.Name(), t, v.Embedded())
		} else {
			out = types.NewVar(v.Pos(), v.Pkg(), v.Name(), t)
		}
	}
	s.vars[v] = out
	return out
}

func (s *subst) selection(sel Selection) Selection {
	recv := s.typ(sel.Recv())
	if recv == sel.Recv() {
		return sel
	}
	out := &selection{kind: sel.Kind(), recv: recv, obj: sel.Obj(), index: sel.Index()}
	if sel.Kind() != types.FieldVal {
		// the constraint's method is now the method of the type argument
		if obj, index, _ := types.LookupFieldOrMethod(recv, true, sel.Obj().Pkg(), sel.Obj().Name()); obj != nil {
			out.obj, out.index = obj, index
		}
	}
	return out
}

// ---- types ----

// typ replaces the type parameters in t. It returns t itself if t has none.
func (s *subst) typ(t types.Type) types.Type {
	switch t := t.(type) {
	case *types.TypeParam:
		if arg := s.args[t]; arg != nil {
			return arg
		}
	case *types.Alias:
		if u := s.typ(types.Unalias(t)); u != types.Unalias(t) {
			return u
		}
	case *types.Pointer:
		if e := s.typ(t.Elem()); e != t.Elem() {
			return types.NewPointer(e)
		}
	case *types.Slice:
		if e := s.typ(t.Elem()); e != t.Elem() {
			return types.NewSlice(e)
		}
	case *types.Array:
		if e := s.typ(t.Elem()); e != t.Elem() {
			return types.NewArray(e, t.Len())
		}
	case *types.Chan:
		if e := s.typ(t.Elem()); e != t.Elem() {
			return types.NewChan(t.Dir(), e)
		}
	case *types.Map:
		if k, e := s.typ(t.Key()), s.typ(t.Elem()); k != t.Key() || e != t.Elem() {
			return types.NewMap(k, e)
		}
	case *types.Tuple:
		return s.tuple(t)
	case *types.Signature:
		return s.signature(t, nil)
	case *types.Struct:
		fields := make([]*types.Var, t.NumFields())
		tags := make([]string, t.NumFields())
		changed := false
		for i := range fields {
			f := t.Field(i)
			ft := s.typ(f.Type())
			fields[i], tags[i] = f, t.Tag(i)
			if ft != f.Type() {
				fields[i] = types.NewField(f.Pos(), f.Pkg(), f.Name(), ft, f.Embedded())
				changed = true
			}
		}
		if changed {
			return types.NewStruct(fields, tags)
		}
	case *types.Interface:
		methods := make([]*types.Func, t.NumExplicitMethods())
		changed := false
		for i := range methods {
			f := t.ExplicitMethod(i)
			methods[i] = f
			if sig := s.typ(f.Type()); sig != f.Type() {
				methods[i] = types.NewFunc(f.Pos(), f.Pkg(), f.Name(), sig.(*types.Signature))
				changed = true
			}
		}
		embedded := make([]types.Type, t.NumEmbeddeds())
		for i := range embedded {
			embedded[i] = s.typ(t.EmbeddedType(i))
			changed = changed || embedded[i] != t.EmbeddedType(i)
		}
		if changed {
			return types.NewInterfaceType(methods, embedded).Complete()
		}
	case *types.Named:
		return s.named(t)
	}
	return t
}

func (s *subst) named(t *types.Named) types.Type {
	obj := t.Obj()
	if obj.Pos() > s.decl.Pos() && obj.Pos() < s.decl.End() && obj.Pkg() == s.m.Pkg {
		// a type the function declares: each copy has its own
		if done := s.locals[obj]; done != nil {
			return done
		}
		name := types.NewTypeName(obj.Pos(), obj.Pkg(), obj.Name()+s.argNames, nil)
		s.m.localTypes[name] = s.key
		out := types.NewNamed(name, nil, nil)
		s.locals[obj] = out
		out.SetUnderlying(s.typ(t.Underlying()))
		return out
	}
	if t.TypeArgs().Len() == 0 {
		return t
	}
	args := make([]types.Type, t.TypeArgs().Len())
	changed := false
	for i := range args {
		args[i] = s.typ(t.TypeArgs().At(i))
		changed = changed || args[i] != t.TypeArgs().At(i)
	}
	if !changed {
		return t
	}
	out, err := types.Instantiate(s.m.context, t.Origin(), args, false)
	if err != nil {
		return t
	}
	return out
}

func (s *subst) tuple(t *types.Tuple) *types.Tuple {
	vars := make([]*types.Var, t.Len())
	changed := false
	for i := range vars {
		v := t.At(i)
		vars[i] = v
		if vt := s.typ(v.Type()); vt != v.Type() {
			vars[i] = types.NewParam(v.Pos(), v.Pkg(), v.Name(), vt)
			changed = true
		}
	}
	if !changed {
		return t
	}
	return types.NewTuple(vars...)
}

func (s *subst) signature(t *types.Signature, recv *types.Var) *types.Signature {
	params, results := s.tuple(t.Params()), s.tuple(t.Results())
	if recv == nil && params == t.Params() && results == t.Results() {
		return t
	}
	if recv != nil {
		recv = types.NewParam(recv.Pos(), recv.Pkg(), recv.Name(), s.typ(recv.Type()))
	}
	return types.NewSignatureType(recv, nil, nil, params, results, t.Variadic())
}

// TypeName is how Go's own messages name a type.
func TypeName(t types.Type) string {
	s := types.TypeString(t, (*types.Package).Name)
	s = anyWord.ReplaceAllString(s, "${1}interface {}")
	s = strings.ReplaceAll(s, "interface{", "interface {")
	// Type arguments have no space between them: P[int,string].
	var b strings.Builder
	var open []rune
	for i, r := range s {
		switch r {
		case '[', '(', '{':
			open = append(open, r)
		case ']', ')', '}':
			open = open[:len(open)-1]
		case ' ':
			if i > 0 && s[i-1] == ',' && len(open) > 0 && open[len(open)-1] == '[' {
				continue
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}

var anyWord = regexp.MustCompile(`(^|[^.\w])any\b`)

// TypeKey is a string that two types share exactly when they are identical.
func (m *Model) TypeKey(t types.Type) string {
	var b strings.Builder
	m.writeType(&b, t)
	return b.String()
}

// writeType writes a type so that only identical types look the same:
// types.TypeString keeps aliases, and prints two local types that have one
// name alike.
func (m *Model) writeType(b *strings.Builder, t types.Type) {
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
			b.WriteString("#" + strconv.Itoa(int(obj.Pos())) + "(" + m.localTypes[obj] + ")")
		}
		if args := t.TypeArgs(); args.Len() > 0 {
			list("<", args.Len(), func(i int) { m.writeType(b, args.At(i)) }, ">")
		}
	case *types.Pointer:
		b.WriteString("*")
		m.writeType(b, t.Elem())
	case *types.Slice:
		b.WriteString("[]")
		m.writeType(b, t.Elem())
	case *types.Array:
		fmt.Fprintf(b, "[%d]", t.Len())
		m.writeType(b, t.Elem())
	case *types.Map:
		b.WriteString("map[")
		m.writeType(b, t.Key())
		b.WriteString("]")
		m.writeType(b, t.Elem())
	case *types.Chan:
		fmt.Fprintf(b, "chan%d(", t.Dir())
		m.writeType(b, t.Elem())
		b.WriteString(")")
	case *types.Signature:
		tuple := func(tup *types.Tuple) {
			list("(", tup.Len(), func(i int) { m.writeType(b, tup.At(i).Type()) }, ")")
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
			m.writeType(b, f.Type())
		}, "}")
	case *types.Interface:
		methods := make([]*types.Func, t.NumMethods())
		for i := range methods {
			methods[i] = t.Method(i)
		}
		sort.Slice(methods, func(i, j int) bool { return methods[i].Id() < methods[j].Id() })
		list("interface{", len(methods), func(i int) {
			b.WriteString(methods[i].Id())
			m.writeType(b, methods[i].Type())
		}, "}")
	default:
		b.WriteString(t.String())
	}
}
