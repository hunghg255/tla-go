package interp

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/types"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Value is one Go value as the interpreter holds it:
//
//	int64, float64, bool, string   numbers, booleans and strings
//	uint64                         an unsigned integer too large for int64
//	Nil                            nil of an interface or error
//	IfaceVal                       an interface that holds a value
//	SliceVal                       a slice header over an *ArrayObj
//	*ArrayVal                      a Go array (a value type)
//	*MapObj                        a map (nil map is a nil *MapObj)
//	*StructVal                     a struct (a value type)
//	PtrVal                         a pointer to a struct
//	*ErrorObj                      an error made by errors.New or fmt.Errorf
//	*MutexObj, *RWMutexObj,
//	*WaitGroupObj                  a sync.Mutex, RWMutex or WaitGroup
//	SyncPtr                        a pointer to one of those
//	Tuple                          several results of one call
//	*FuncVal                       a non-nil function value (nil is Nil)
type Value any

// Nil is the nil of interfaces and errors.
type Nil struct{}

// ArrayObj is the backing array of slices; several slices may share one.
type ArrayObj struct{ Elems []Value }

// SliceVal is a slice header.
type SliceVal struct {
	Arr           *ArrayObj
	Off, Len, Cap int
}

// ArrayVal is a fixed-size Go array.
type ArrayVal struct{ Elems []Value }

// StructVal is a struct value.
type StructVal struct {
	Type   types.Type // *types.Named or *types.Struct
	Fields []Value
}

// PtrVal points at a struct.
type PtrVal struct{ Target *StructVal }

// ErrorObj is an error value; errors compare by identity, as in Go.
type ErrorObj struct {
	Msg  string
	Wrap Value // the error wrapped with %w, or nil

	Runtime bool // a runtime.Error, which recover returned
}

// MutexObj is a sync.Mutex.
type MutexObj struct{ Held bool }

// MapObj is a map. Entries are kept by their key's keyString.
type MapObj struct {
	Entries map[string]*MapEntry
	added   int // entries ever added, to number them
}

// MapEntry is one key and value of a map.
type MapEntry struct {
	Key, Val Value
	seq      int // when it was added: the order of keys that look the same
}

// Tuple holds the results of a call with several results.
type Tuple []Value

// FuncVal is a non-nil function value: a function or method declared in
// the model (a method value carries its receiver), or a function literal
// with the variables it captures. It never changes once made.
type FuncVal struct {
	Decl *ast.FuncDecl
	Recv Value // the bound receiver of a method value
	Lit  *ast.FuncLit
	Env  *Scope // a literal's captured variables, shared with where they live
	Via  string // I.M, for a method value of an interface I
}

// Name is how a trace shows the function: F, T.M, (*T).M, or literal.
func (f *FuncVal) Name() string {
	if f.Via != "" {
		return f.Via
	}
	if f.Decl == nil {
		return "literal"
	}
	if f.Decl.Recv == nil || len(f.Decl.Recv.List) == 0 {
		return f.Decl.Name.Name
	}
	t := f.Decl.Recv.List[0].Type
	star, isPtr := t.(*ast.StarExpr)
	if isPtr {
		t = star.X
	}
	switch g := t.(type) { // the receiver of a generic type: Stack[T]
	case *ast.IndexExpr:
		t = g.X
	case *ast.IndexListExpr:
		t = g.X
	}
	id, ok := t.(*ast.Ident)
	switch {
	case !ok:
		return f.Decl.Name.Name
	case isPtr:
		return "(*" + id.Name + ")." + f.Decl.Name.Name
	}
	return id.Name + "." + f.Decl.Name.Name
}

func newMap() *MapObj { return &MapObj{Entries: map[string]*MapEntry{}} }

// put sets the value of a key.
func (m *MapObj) put(k, v Value) {
	key := keyString(k)
	if e, ok := m.Entries[key]; ok {
		e.Val = v
		return
	}
	m.added++
	m.Entries[key] = &MapEntry{Key: k, Val: v, seq: m.added}
}

// find returns the entry of a key, or nil.
func (id identity) find(m *MapObj, k Value) *MapEntry {
	if e := m.Entries[keyString(k)]; e != nil || id == nil || !holdsPointer(k) {
		return e
	}
	for _, e := range m.Entries { // the map and the key may be of two states
		if id.equal(e.Key, k) {
			return e
		}
	}
	return nil
}

// SortedEntries returns the entries of a map ordered by key. Keys that hold
// a pointer or an error have no order in Go: they are ordered by what they
// point to, then by when they were added, never by address, so that a state
// is encoded and a range loop runs the same way every time.
func (m *MapObj) SortedEntries() []*MapEntry {
	if m == nil {
		return nil
	}
	out := make([]*MapEntry, 0, len(m.Entries))
	for _, e := range m.Entries {
		out = append(out, e)
	}
	if len(out) < 2 {
		return out
	}
	byContent := false
	for _, e := range out {
		byContent = byContent || holdsPointer(e.Key)
	}
	if !byContent {
		sort.Slice(out, func(i, j int) bool { return compareValues(out[i].Key, out[j].Key) < 0 })
		return out
	}
	content := make(map[*MapEntry]string, len(out))
	for _, e := range out {
		enc := newEncoder(nil)
		enc.value(e.Key)
		content[e] = string(enc.buf)
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := content[out[i]], content[out[j]]; a != b {
			return a < b
		}
		return out[i].seq < out[j].seq
	})
	return out
}

// holdsPointer reports whether a map key is, or has inside it, a pointer or
// an interface, nil ones included: keys Go gives no order.
func holdsPointer(v Value) bool {
	switch v := v.(type) {
	case PtrVal, *ErrorObj, Nil, IfaceVal:
		return true
	case *StructVal:
		for _, f := range v.Fields {
			if holdsPointer(f) {
				return true
			}
		}
	case *ArrayVal:
		for _, e := range v.Elems {
			if holdsPointer(e) {
				return true
			}
		}
	}
	return false
}

// holdsNaN reports whether a map key is, or has inside it, a NaN.
func holdsNaN(v Value) bool {
	switch v := v.(type) {
	case float64:
		return math.IsNaN(v)
	case IfaceVal:
		return holdsNaN(v.Val)
	case *StructVal:
		for _, f := range v.Fields {
			if holdsNaN(f) {
				return true
			}
		}
	case *ArrayVal:
		for _, e := range v.Elems {
			if holdsNaN(e) {
				return true
			}
		}
	}
	return false
}

func (s SliceVal) elems() []Value {
	if s.Arr == nil {
		return nil
	}
	return s.Arr.Elems[s.Off : s.Off+s.Len]
}

// keyString is a string for a comparable value, used as map key: two values
// have the same one exactly when they are ==. A pointer's is its address, so
// cloning a map works its keys out again.
func keyString(v Value) string {
	var b strings.Builder
	writeKey(&b, v)
	return b.String()
}

func writeKey(b *strings.Builder, v Value) {
	if isNilValue(v) {
		b.WriteString("nil")
		return
	}
	switch v := v.(type) {
	case int64:
		b.WriteString("i")
		b.WriteString(strconv.FormatInt(v, 10))
	case uint64:
		b.WriteString("i")
		b.WriteString(strconv.FormatUint(v, 10))
	case float64:
		if v == 0 {
			v = 0 // -0 is the same key
		}
		b.WriteString("f")
		b.WriteString(strconv.FormatFloat(v, 'g', -1, 64))
	case bool:
		if v {
			b.WriteString("T")
		} else {
			b.WriteString("F")
		}
	case string:
		b.WriteString(strconv.Quote(v))
	case *StructVal:
		b.WriteString("{")
		for _, f := range v.Fields {
			writeKey(b, f)
			b.WriteString(",")
		}
		b.WriteString("}")
	case *ArrayVal:
		b.WriteString("[")
		for _, f := range v.Elems {
			writeKey(b, f)
			b.WriteString(",")
		}
		b.WriteString("]")
	case PtrVal:
		fmt.Fprintf(b, "p%p", v.Target)
	case TimeVal:
		writeTimeKey(b, v.T)
	case IfaceVal:
		b.WriteString("I" + strconv.Quote(v.T.Key))
		writeKey(b, v.Val)
	case *ErrorObj:
		fmt.Fprintf(b, "e%p", v)
	default:
		fmt.Fprintf(b, "?%T", v)
	}
}

// compareValues orders values of one type: numbers, strings, bools,
// structs and arrays field by field.
func compareValues(a, b Value) int {
	switch a := a.(type) {
	case TimeVal:
		if bv, ok := b.(TimeVal); ok {
			return a.T.Compare(bv.T)
		}
	case uint64: // larger than any int64
		bv, ok := b.(uint64)
		switch {
		case !ok || a > bv:
			return 1
		case a < bv:
			return -1
		}
		return 0
	case int64:
		if _, ok := b.(uint64); ok {
			return -1
		}
		if bv, ok := b.(int64); ok {
			switch {
			case a < bv:
				return -1
			case a > bv:
				return 1
			}
			return 0
		}
	case float64:
		if bv, ok := b.(float64); ok {
			return cmp.Compare(a, bv) // a NaN is below every number, as slices.Sort has it
		}
	case string:
		if bv, ok := b.(string); ok {
			return strings.Compare(a, bv)
		}
	case bool:
		if bv, ok := b.(bool); ok {
			switch {
			case a == bv:
				return 0
			case !a:
				return -1
			}
			return 1
		}
	case *StructVal:
		if bv, ok := b.(*StructVal); ok {
			for i := range a.Fields {
				if c := compareValues(a.Fields[i], bv.Fields[i]); c != 0 {
					return c
				}
			}
			return 0
		}
	case *ArrayVal:
		if bv, ok := b.(*ArrayVal); ok {
			for i := range a.Elems {
				if c := compareValues(a.Elems[i], bv.Elems[i]); c != 0 {
					return c
				}
			}
			return 0
		}
	}
	return strings.Compare(keyString(a), keyString(b))
}

// identity maps the objects of the state before a step to the same objects
// after it. Stepping copies the state, so a rule that compares a pointer
// with tla.Old's compares two copies of one object.
type identity map[any]any

// same reports whether two objects are one, in the state before the step or
// after it.
func (id identity) same(a, b any) bool {
	if a == b {
		return true
	}
	if x, ok := id[a]; ok {
		a = x
	}
	if x, ok := id[b]; ok {
		b = x
	}
	return a == b
}

// pickValue is the builtin min or max of two values.
func pickValue(name string, a, b Value) Value {
	if x, ok := a.(float64); ok {
		if y, ok := b.(float64); ok { // Go's own, for NaN and -0
			if name == "min" {
				return min(x, y)
			}
			return max(x, y)
		}
	}
	if c := compareValues(b, a); name == "min" && c < 0 || name == "max" && c > 0 {
		return b
	}
	return a
}

// equal is Go's == on two values of one type. It panics with an uncomparable
// where Go does.
func (id identity) equal(a, b Value) bool {
	switch av := a.(type) {
	case *StructVal:
		bv, ok := b.(*StructVal)
		if !ok {
			return false
		}
		for i := range av.Fields {
			if !id.equal(av.Fields[i], bv.Fields[i]) {
				return false
			}
		}
		return true
	case *ArrayVal:
		bv, ok := b.(*ArrayVal)
		if !ok {
			return false
		}
		for i := range av.Elems {
			if !id.equal(av.Elems[i], bv.Elems[i]) {
				return false
			}
		}
		return true
	case SliceVal:
		return isNilValue(b) && av.Arr == nil
	case *MapObj:
		return isNilValue(b) && av == nil
	case PtrVal:
		if bv, ok := b.(PtrVal); ok {
			return id.same(av.Target, bv.Target)
		}
		return isNilValue(b) && av.Target == nil
	case Nil:
		return isNilValue(b)
	case IfaceVal:
		bv, ok := b.(IfaceVal)
		if !ok || av.T.Key != bv.T.Key {
			return false
		}
		if !types.Comparable(av.T.Type) || holdsSync(av.T.Type) {
			panic(uncomparable{av.T.Type})
		}
		return id.equal(av.Val, bv.Val)
	case *ErrorObj:
		bv, ok := b.(*ErrorObj)
		if ok && av != nil && bv != nil && av != bv && av.Runtime && bv.Runtime && av.Msg == bv.Msg {
			panic(uncomparable{}) // some are equal by value, and some hold an address
		}
		return ok && id.same(av, bv)
	case *ChanObj:
		if bv, ok := b.(*ChanObj); ok {
			return id.same(av, bv)
		}
		return isNilValue(b) && av == nil
	case SyncPtr:
		if bv, ok := b.(SyncPtr); ok {
			return id.same(av.Obj, bv.Obj)
		}
		return isNilValue(b) && av.Obj == nil
	case TimerVal:
		if bv, ok := b.(TimerVal); ok {
			return id.same(av.Ch, bv.Ch)
		}
		return isNilValue(b) && av.Ch == nil
	}
	if isNilValue(b) {
		return isNilValue(a)
	}
	return a == b
}

func isNilValue(v Value) bool {
	switch v := v.(type) {
	case Nil:
		return true
	case nil:
		return true
	case SliceVal:
		return v.Arr == nil
	case *MapObj:
		return v == nil
	case PtrVal:
		return v.Target == nil
	case *ErrorObj:
		return v == nil
	case *ChanObj:
		return v == nil
	case SyncPtr:
		return v.Obj == nil
	case TimerVal:
		return v.Ch == nil
	}
	return false
}

// copyValue copies the value-type parts of v (structs and arrays), as Go
// does on assignment. Maps, slices and pointers keep pointing at the same
// objects.
func copyValue(v Value) Value {
	switch v := v.(type) {
	case *StructVal:
		out := &StructVal{Type: v.Type, Fields: make([]Value, len(v.Fields))}
		for i, f := range v.Fields {
			out.Fields[i] = copyValue(f)
		}
		return out
	case *ArrayVal:
		out := &ArrayVal{Elems: make([]Value, len(v.Elems))}
		for i, f := range v.Elems {
			out.Elems[i] = copyValue(f)
		}
		return out
	case *MutexObj, *RWMutexObj, *WaitGroupObj:
		return copySync(v)
	}
	return v
}

// Format prints a value the way the trace shows it.
func Format(v Value) string {
	var b strings.Builder
	format(&b, v)
	return b.String()
}

func format(b *strings.Builder, v Value) { (&printer{b: b}).format(v) }

// printer remembers the pointers, maps and slices it is inside, to print
// "..." where a value leads back to itself.
type printer struct {
	b    *strings.Builder
	path []any
}

// enter reports whether key is new on the path, and adds it.
func (p *printer) enter(key any) bool {
	for _, k := range p.path {
		if k == key {
			p.b.WriteString("...")
			return false
		}
	}
	p.path = append(p.path, key)
	return true
}

func (p *printer) leave() { p.path = p.path[:len(p.path)-1] }

func (p *printer) format(v Value) {
	b := p.b
	switch v := v.(type) {
	case int64:
		b.WriteString(strconv.FormatInt(v, 10))
	case uint64:
		b.WriteString(strconv.FormatUint(v, 10))
	case float64:
		if v == math.Trunc(v) && math.Abs(v) < 1e15 {
			b.WriteString(strconv.FormatFloat(v, 'f', 1, 64))
		} else {
			b.WriteString(strconv.FormatFloat(v, 'g', -1, 64))
		}
	case bool:
		b.WriteString(strconv.FormatBool(v))
	case string:
		b.WriteString(strconv.Quote(v))
	case Nil, nil:
		b.WriteString("nil")
	case SliceVal:
		if v.Len == 0 {
			b.WriteString("nil")
			return
		}
		b.WriteString("[")
		if p.enter(v) {
			for i, e := range v.elems() {
				if i > 0 {
					b.WriteString(", ")
				}
				p.format(e)
			}
			p.leave()
		}
		b.WriteString("]")
	case *ArrayVal:
		b.WriteString("[")
		for i, e := range v.Elems {
			if i > 0 {
				b.WriteString(", ")
			}
			p.format(e)
		}
		b.WriteString("]")
	case *MapObj:
		if v == nil {
			b.WriteString("nil")
			return
		}
		b.WriteString("{")
		if p.enter(v) {
			byText := false
			var parts []string
			for _, e := range v.SortedEntries() {
				q := &printer{b: &strings.Builder{}, path: p.path}
				q.format(e.Key)
				q.b.WriteString(": ")
				q.format(e.Val)
				parts = append(parts, q.b.String())
				byText = byText || holdsPointer(e.Key)
			}
			if byText { // the order the compiled code can print them in, too
				sort.Strings(parts)
			}
			b.WriteString(strings.Join(parts, ", "))
			p.leave()
		}
		b.WriteString("}")
	case *StructVal:
		st := structOf(v.Type)
		if named, ok := v.Type.(*types.Named); ok {
			b.WriteString(bareName(named))
		}
		b.WriteString("{")
		for i, f := range v.Fields {
			if i > 0 {
				b.WriteString(", ")
			}
			if st != nil {
				b.WriteString(st.Field(i).Name())
				b.WriteString(": ")
			}
			p.format(f)
		}
		b.WriteString("}")
	case PtrVal:
		if v.Target == nil {
			b.WriteString("nil")
			return
		}
		b.WriteString("&")
		if p.enter(v.Target) {
			p.format(v.Target)
			p.leave()
		}
	case *ErrorObj:
		if v == nil {
			b.WriteString("nil")
			return
		}
		b.WriteString("error(")
		b.WriteString(strconv.Quote(errorMessage(v)))
		b.WriteString(")")
	case SyncPtr:
		if v.Obj == nil {
			b.WriteString("nil")
			return
		}
		b.WriteString("&")
		p.format(v.Obj)
	case *WaitGroupObj:
		b.WriteString(formatWaitGroup(v))
	case *RWMutexObj:
		b.WriteString(formatRWMutex(v))
	case *MutexObj:
		if v.Held {
			b.WriteString("locked")
		} else {
			b.WriteString("unlocked")
		}
	case IfaceVal:
		p.iface(v)
	case *FuncVal:
		b.WriteString("func ")
		b.WriteString(v.Name())
	case TimeVal:
		b.WriteString(FormatTime(v.T))
	case *ChanObj:
		if v == nil {
			b.WriteString("nil")
			return
		}
		formatChan(b, v)
	case TimerVal:
		if v.Ch == nil {
			b.WriteString("nil")
			return
		}
		b.WriteString("&")
		formatChan(b, v.Ch)
	case Tuple:
		b.WriteString("(")
		for i, e := range v {
			if i > 0 {
				b.WriteString(", ")
			}
			p.format(e)
		}
		b.WriteString(")")
	default:
		fmt.Fprintf(b, "%v", v)
	}
}

// iface prints what an interface holds. It names the type where the value
// alone does not show it: int64(3) is not 3, and a nil pointer in an
// interface is not nil.
func (p *printer) iface(v IfaceVal) {
	if ptr, ok := v.T.Type.Underlying().(*types.Pointer); ok && isNilValue(v.Val) {
		if named, ok := types.Unalias(ptr.Elem()).(*types.Named); ok {
			p.b.WriteString("(*" + bareName(named) + ")(nil)")
			return
		}
	}
	name := ""
	if basic, ok := v.T.Type.Underlying().(*types.Basic); ok {
		if named, ok := types.Unalias(v.T.Type).(*types.Named); ok {
			name = bareName(named)
		} else if k := basic.Kind(); k != types.Int && k != types.String && k != types.Bool && k != types.Float64 {
			name = types.Typ[k].Name()
		}
	}
	if name == "" {
		p.format(v.Val)
		return
	}
	p.b.WriteString(name + "(")
	p.format(v.Val)
	p.b.WriteString(")")
}

func errorMessage(e *ErrorObj) string { return e.Msg }

func structOf(t types.Type) *types.Struct {
	if t == nil {
		return nil
	}
	st, _ := t.Underlying().(*types.Struct)
	return st
}

// SliceElems returns the elements a slice shows.
func SliceElems(s SliceVal) []Value { return s.elems() }
