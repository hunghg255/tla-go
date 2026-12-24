package interp

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/types"
	"strconv"
	"strings"
	"time"

	"github.com/hunghg255/tla-go/internal/model"
)

// ---- domains: the values the checker tries ----

// Domain lists the values tried for a parameter or a //tla:any variable.
func (in *Interp) Domain(t types.Type, at ast.Node) []Value {
	if syncName(t) != "" {
		return []Value{in.Zero(t, at)} // an argument's lock starts unlocked
	}
	if isSyncPtr(t) {
		return []Value{SyncPtr{}, SyncPtr{Obj: in.Zero(t.(*types.Pointer).Elem(), at)}}
	}
	if named, ok := t.(*types.Named); ok {
		if consts := in.m.Consts[named]; len(consts) > 0 {
			out := make([]Value, len(consts))
			for i, c := range consts {
				out[i] = in.constValue(types.TypeAndValue{Type: c.Type(), Value: c.Val()})
			}
			return out
		}
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		info := u.Info()
		switch {
		case info&types.IsBoolean != 0:
			return []Value{false, true}
		case info&types.IsString != 0:
			out := make([]Value, len(in.opts.Strings))
			for i, s := range in.opts.Strings {
				out[i] = s
			}
			return out
		case info&types.IsInteger != 0:
			lo := in.opts.IntMin
			if info&types.IsUnsigned != 0 && lo < 0 {
				lo = 0
			}
			var out []Value
			for i := lo; i <= in.opts.IntMax; i++ {
				out = append(out, wrap(i, t))
			}
			return out
		case info&types.IsFloat != 0:
			return []Value{float64(-1), float64(0), 0.5, float64(1)}
		}
	case *types.Struct:
		combos := [][]Value{{}}
		for i := 0; i < u.NumFields(); i++ {
			combos = product(combos, in.Domain(u.Field(i).Type(), at))
		}
		out := make([]Value, len(combos))
		for i, c := range combos {
			out[i] = &StructVal{Type: t, Fields: c}
		}
		return out
	case *types.Array:
		combos := [][]Value{{}}
		elem := in.Domain(u.Elem(), at)
		for i := int64(0); i < u.Len(); i++ {
			combos = product(combos, elem)
		}
		out := make([]Value, len(combos))
		for i, c := range combos {
			out[i] = &ArrayVal{Elems: c}
		}
		return out
	case *types.Slice:
		elem := in.Domain(u.Elem(), at)
		out := []Value{SliceVal{}}
		combos := [][]Value{{}}
		for n := 1; n <= in.opts.MaxLen; n++ {
			combos = product(combos, elem)
			for _, c := range combos {
				out = append(out, SliceVal{Arr: &ArrayObj{Elems: c}, Len: n, Cap: n})
			}
		}
		return out
	case *types.Map:
		keys := in.Domain(u.Key(), at)
		vals := in.Domain(u.Elem(), at)
		var out []Value
		var build func(start int, m []*MapEntry)
		build = func(start int, entries []*MapEntry) {
			mo := newMap()
			for _, e := range entries {
				mo.put(e.Key, e.Val)
			}
			out = append(out, mo)
			if len(entries) == in.opts.MaxLen {
				return
			}
			for k := start; k < len(keys); k++ {
				for _, v := range vals {
					build(k+1, append(append([]*MapEntry(nil), entries...), &MapEntry{Key: keys[k], Val: v}))
				}
			}
		}
		build(0, nil)
		return out
	case *types.Pointer:
		out := []Value{PtrVal{}}
		for _, v := range in.Domain(u.Elem(), at) {
			sv, ok := v.(*StructVal)
			if !ok {
				in.unsupported(at, "pointers to values other than structs")
			}
			out = append(out, PtrVal{Target: sv})
		}
		return out
	}
	in.unsupported(at, "trying every value of %s; give the parameter a named type with constants, or use //tla:values", t)
	return nil
}

func product(combos [][]Value, vals []Value) [][]Value {
	var out [][]Value
	for _, c := range combos {
		for _, v := range vals {
			out = append(out, append(append([]Value(nil), c...), v))
		}
	}
	return out
}

// ArgCombos lists every argument list an action is called with.
func (in *Interp) ArgCombos(a *model.Action) (out [][]Value, err error) {
	defer in.catch(&err)
	combos := [][]Value{{}}
	for _, p := range a.Params {
		var vals []Value
		if p.Values != nil {
			for _, src := range p.Values {
				tv, err := types.Eval(in.m.Fset, in.m.Pkg, a.Decl.Pos(), src)
				if err != nil {
					in.unsupported(a.Decl, "//tla:values %s: %v", p.Name, err)
				}
				if tv.Value == nil {
					in.unsupported(a.Decl, "//tla:values %s: %s is not a constant", p.Name, src)
				}
				vals = append(vals, in.constArg(tv, p.Type, a.Decl))
			}
		} else {
			vals = in.Domain(p.Type, a.Decl)
		}
		combos = product(combos, vals)
	}
	return combos, nil
}

// constArg is a constant as an argument of type t.
func (in *Interp) constArg(tv types.TypeAndValue, t types.Type, at ast.Node) Value {
	if !isInterface(t) {
		return in.constValue(types.TypeAndValue{Type: t, Value: tv.Value})
	}
	tv.Type = types.Default(tv.Type)
	return in.assignTo(in.constValue(tv), tv.Type, t, at)
}

// ConstArgs evaluates Go constant expressions as the arguments of a, for
// a call that --replay names outside the values a check tries.
func (in *Interp) ConstArgs(a *model.Action, srcs []string) (out []Value, err error) {
	defer in.catch(&err)
	if len(srcs) != len(a.Params) {
		return nil, fmt.Errorf("%s takes %d arguments, not %d", a.Name, len(a.Params), len(srcs))
	}
	for i, p := range a.Params {
		tv, err := types.Eval(in.m.Fset, in.m.Pkg, a.Decl.Pos(), srcs[i])
		if err != nil {
			return nil, fmt.Errorf("argument %d: %v", i+1, err)
		}
		if tv.Value == nil {
			return nil, fmt.Errorf("argument %d: %s is not a constant", i+1, srcs[i])
		}
		out = append(out, in.constArg(tv, p.Type, a.Decl))
	}
	return out, nil
}

// InitStates builds every initial state.
func (in *Interp) InitStates() (out []*State, err error) {
	defer in.catch(&err)
	combos := [][]Value{{}}
	var anyVars []*model.Var
	for _, v := range in.m.Vars {
		if v.IsAny {
			anyVars = append(anyVars, v)
			combos = product(combos, in.Domain(v.Obj.Type(), in.declOf(v)))
		}
	}
	for _, combo := range combos {
		s := &State{Globals: make([]Value, len(in.m.Vars))}
		for _, a := range in.m.Actions {
			if a.MaxCalls > 0 {
				s.Calls = make([]int, len(in.m.Actions))
			}
		}
		for i, v := range in.m.Vars {
			s.Globals[i] = in.Zero(v.Obj.Type(), in.declOf(v))
		}
		c := &cloner{memo: map[any]any{}}
		for i, v := range anyVars {
			s.Globals[v.Index] = c.value(combo[i])
		}
		in.globals = s.Globals
		in.cur = s
		in.steps = 0
		in.clock = 0
		for _, init := range in.m.Info.InitOrder {
			idx, ok := in.m.VarIndex[init.Lhs[0]]
			if !ok {
				continue
			}
			s.Globals[idx] = in.evalTo(init.Rhs, nil, init.Lhs[0].Type())
		}
		for _, decl := range in.m.Inits {
			in.callUser(decl, decl, nil, nil)
		}
		out = append(out, s)
	}
	return out, nil
}

func (in *Interp) declOf(v *model.Var) ast.Node {
	if v.Init != nil {
		return v.Init
	}
	for _, f := range in.m.Files {
		if f.Pos() <= v.Obj.Pos() && v.Obj.Pos() <= f.End() {
			return &ast.Ident{NamePos: v.Obj.Pos(), Name: v.Name}
		}
	}
	return in.m.Files[0]
}

// ---- steps ----

// Step is one transition out of a state.
type Step struct {
	Next   *State
	Label  string
	Key    string         // the fairness key: the call, without the task number
	Action int            // the action the step belongs to; -1 for time passing and goroutines init started
	Fair   model.Fairness // the fairness of the step: its action's or its goroutine's
	Call   *Call
	same   identity // which objects of the state before are which of Next
}

// Call says what a step did: started an action call, or resumed a task.
type Call struct {
	Action  int
	Args    []Value
	TaskID  int   // the task the call became or resumed; 0 if it finished at once
	Resume  bool  // a resume of task TaskID
	Tick    bool  // time passed; no call
	Choices []int // the ways it went where it could go several (see Branch)
}

// ErrNotEnabled means the step cannot be taken (a waiting task whose mutex
// is still held).
var ErrNotEnabled = errors.New("not enabled")

func lowestFreeID(tasks []*Task) int {
	for id := 1; ; id++ {
		used := false
		for _, t := range tasks {
			if t.ID == id {
				used = true
			}
		}
		if !used {
			return id
		}
	}
}

// Starts calls an action in state s: one branch per way its select
// statements can go.
func (in *Interp) Starts(s *State, action int, args []Value) []Branch {
	return in.branches(func() (*Step, error) { return in.start(s, action, args) })
}

// StartWith calls an action with the choices a schedule gives.
func (in *Interp) StartWith(s *State, action int, args []Value, choices []int) (*Step, error) {
	return in.with(choices, func() (*Step, error) { return in.start(s, action, args) })
}

// Resumes continues the i-th task in flight, one branch per way it can go.
func (in *Interp) Resumes(s *State, i int) []Branch {
	return in.branches(func() (*Step, error) { return in.resume(s, i) })
}

// ResumeWith continues the i-th task with the choices a schedule gives.
func (in *Interp) ResumeWith(s *State, i int, choices []int) (*Step, error) {
	return in.with(choices, func() (*Step, error) { return in.resume(s, i) })
}

func (in *Interp) start(s *State, action int, args []Value) (step *Step, err error) {
	defer in.catch(&err)
	next, same := clone(s)
	in.globals = next.Globals
	in.cur = next
	in.old = nil
	in.steps, in.once = 0, nil
	in.clock = s.Clock
	a := in.m.Actions[action]
	if a.MaxCalls > 0 && s.Calls[action] >= a.MaxCalls {
		return nil, ErrNotEnabled
	}
	c := &cloner{memo: map[any]any{}}
	t := in.newCallTask(a.Decl, nil, c.values(args), a.Decl, nil)
	t.Action = action
	t.Args = args
	t.Fair = a.Fairness
	in.running = t
	defer func() { in.running = nil }()
	label := in.CallLabel(action, args)
	st, _ := in.run(t, false)
	if a.MaxCalls > 0 && (st != statusDone || !bytes.Equal(in.Encode(next), in.Encode(s))) {
		next.Calls[action]++ // only a call that is a step counts
	}
	fair := a.Fairness
	if st == statusDone {
		return &Step{Next: next, same: same, Label: label, Key: label, Action: action, Fair: fair, Call: &Call{Action: action, Args: args}}, nil
	}
	if t.ID == 0 { // a call that blocked on a channel has its number already
		t.ID = lowestFreeID(next.Tasks)
	}
	next.Tasks = append(next.Tasks, t)
	return &Step{Next: next, same: same, Label: in.TaskLabel(t), Key: label, Action: action, Fair: fair, Call: &Call{Action: action, Args: args, TaskID: t.ID}}, nil
}

func (in *Interp) resume(s *State, i int) (step *Step, err error) {
	if w := s.Tasks[i].Waiting; w != nil && w.Held {
		return nil, ErrNotEnabled
	}
	if u := s.Tasks[i].Until; !u.IsZero() && in.Now(s).Before(u) {
		return nil, ErrNotEnabled // still asleep
	}
	if op := s.Tasks[i].Op; op != nil && op.Chosen < 0 {
		return nil, ErrNotEnabled // blocked on a channel until another step completes it
	}
	if s.Tasks[i].Go {
		defer func() {
			if r, ok := err.(*Refusal); ok && r.Value != nil {
				r.Goroutine = true
			}
		}()
	}
	defer in.catch(&err)
	next, same := clone(s)
	t := next.Tasks[i]
	t.Waiting = nil
	t.Until = time.Time{}
	in.globals = next.Globals
	in.cur = next
	in.old = nil
	in.steps, in.once = 0, nil
	in.clock = s.Clock
	label := in.ResumeLabel(t)
	key := strings.TrimSuffix(label, " [task "+strconv.Itoa(t.ID)+"]")
	t.Fresh = false
	in.running = t
	defer func() { in.running = nil }()
	st, _ := in.run(t, false)
	if st == statusDone && t.WG != nil {
		in.addWaitGroup(t.GoAt, t.WG, -1) // wg.Go: Done when the function returns
	}
	if st == statusDone {
		for k, x := range next.Tasks {
			if x == t {
				next.Tasks = append(next.Tasks[:k:k], next.Tasks[k+1:]...)
				break
			}
		}
	}
	return &Step{Next: next, same: same, Label: label, Key: key, Action: t.Action, Fair: t.Fair,
		Call: &Call{Action: t.Action, Args: t.Args, TaskID: t.ID, Resume: true}}, nil
}

// SetGlobals points the interpreter at a state's variables, for rules.
func (in *Interp) SetGlobals(g []Value) { in.globals = g }
