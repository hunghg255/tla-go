package interp

import (
	"fmt"
	"go/ast"
	"go/types"
	"strings"
)

// crashKind says what recover returns for a RuntimeError.
type crashKind uint8

const (
	crashError  crashKind = iota // a runtime.Error whose text starts with "runtime error: "
	crashPlain                   // a runtime.Error with the text as it is
	crashString                  // a string: package sync and others panic with one
	crashVague                   // a runtime.Error whose text tla-go does not know, or the compiler chooses
	crashFatal                   // nothing: Go ends the program, and no deferred call runs
)

func (in *Interp) fail(n ast.Node, kind crashKind, format string, args ...any) {
	panic(&RuntimeError{Pos: in.m.Pos(n.Pos()), Msg: fmt.Sprintf(format, args...), kind: kind})
}

func (in *Interp) indexRange(e ast.Node, i int64, n int) {
	if i < 0 {
		in.runtimeErr(e, "index out of range [%d]", i)
	}
	in.runtimeErr(e, "index out of range [%d] with length %d", i, n)
}

// sliceBounds fails as x[lo:hi:max] does. limit is x's length or capacity,
// which what names.
func (in *Interp) sliceBounds(e *ast.SliceExpr, lo, hi, max, limit int, what string) {
	bad := func(format string, args ...any) { in.runtimeErr(e, "slice bounds out of range "+format, args...) }
	if e.Slice3 {
		switch {
		case max < 0:
			bad("[::%d]", max)
		case max > limit:
			bad("[::%d] with %s %d", max, what, limit)
		case hi < 0:
			bad("[:%d:]", hi)
		case hi > max:
			bad("[:%d:%d]", hi, max)
		case lo < 0:
			bad("[%d::]", lo)
		}
		bad("[%d:%d:]", lo, hi)
	}
	switch {
	case hi < 0:
		bad("[:%d]", hi)
	case hi > limit:
		bad("[:%d] with %s %d", hi, what, limit)
	case lo < 0:
		bad("[%d:]", lo)
	}
	bad("[%d:%d]", lo, hi)
}

// panicking is a panic that a function's deferred calls run in.
type panicking struct {
	err       error // a *RuntimeError or *Refusal; nil if the function returned
	recovered bool
}

// guard runs f and returns its panic, if it is one that Go lets a deferred
// call recover.
func (in *Interp) guard(f func()) (p error) {
	frame, globals, clock, once := in.frame, in.globals, in.clock, in.once
	defer func() {
		r := recover()
		switch e := r.(type) {
		case nil:
			return
		case *RuntimeError:
			if e.kind == crashFatal {
				panic(r)
			}
			p = e
		case *Refusal:
			if e.Value == nil { // tla.Assume: the call never happened
				panic(r)
			}
			p = e
		default:
			panic(r)
		}
		in.frame, in.globals, in.clock, in.once, in.next = frame, globals, clock, once, nil
	}()
	f()
	return nil
}

// replaced is the panic that goes on when a deferred call that runs in the
// panic p panics with q. The crash of a function stays one if a deferred
// call only panics again with a value of its own.
func replaced(p, q error) error {
	crash, ok := p.(*RuntimeError)
	if r, own := q.(*Refusal); ok && own && !isNilValue(r.Value) {
		return &RuntimeError{Pos: crash.Pos, Msg: crash.Msg, kind: crash.kind, value: r.Value}
	}
	return q
}

// raise is the builtin panic.
func (in *Interp) raise(call *ast.CallExpr, v Value) {
	if e, ok := v.(*ErrorObj); ok && e != nil && e.Runtime { // a recovered crash, raised again
		panic(&RuntimeError{Pos: in.m.Pos(call.Pos()), Msg: e.Msg, value: e})
	}
	panic(&Refusal{Pos: in.m.Pos(call.Pos()), Value: v, call: call, globals: in.globals})
}

// recover is the builtin. It stops a panic only in a function that a
// panicking function deferred, not in one that such a function calls.
func (in *Interp) recover() Value {
	if in.frame == nil || in.frame.panic == nil || in.frame.panic.recovered {
		return Nil{}
	}
	p := in.frame.panic
	p.recovered = true
	switch e := p.err.(type) {
	case *Refusal:
		if isNilValue(e.Value) {
			panic(&Unsupported{e.Pos, "recovering a panic(nil), whose text depends on the version of Go"})
		}
		return e.Value
	case *RuntimeError:
		if e.value == nil {
			switch msg := strings.TrimPrefix(e.Msg, "runtime error: "); e.kind {
			case crashVague:
				panic(&Unsupported{e.Pos, "recovering this panic, whose exact text tla-go does not know"})
			case crashString:
				e.value = IfaceVal{T: in.dynType(types.Typ[types.String]), Val: msg}
			case crashPlain:
				e.value = &ErrorObj{Msg: msg, Runtime: true}
			default:
				e.value = &ErrorObj{Msg: "runtime error: " + msg, Runtime: true}
			}
		}
		return e.value
	}
	return Nil{}
}
