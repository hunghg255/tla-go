// Package replay runs a counterexample against the real, compiled Go code:
// it builds the model's own files with a small main that makes the same
// calls in the same order, pausing goroutines at tla.Yield exactly where
// the trace does, and compares every state with the model's.
package replay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/hunghg255/tla-go/internal/check"
	"github.com/hunghg255/tla-go/internal/interp"
	"github.com/hunghg255/tla-go/internal/model"
	"github.com/hunghg255/tla-go/tla"
)

// Outcome of a replay.
type Outcome struct {
	Skipped bool   // the replay could not run; Reason says why
	Agrees  bool   // the compiled code reached the same states
	Reason  string // why it was skipped, or where it disagreed
}

// Replay runs res's trace on the compiled code.
func Replay(m *model.Model, in *interp.Interp, res *check.Result) Outcome {
	if len(res.Trace) == 0 {
		return Outcome{Skipped: true, Reason: "there is no trace"}
	}
	if m.ChanUse != nil {
		return Outcome{Skipped: true, Reason: "the model uses channels, goroutines or WaitGroups (" + m.Pos(m.ChanUse.Pos()) + "), whose scheduling a replay cannot steer"}
	}
	for _, st := range res.Trace {
		for _, t := range st.State.Tasks {
			if t.Op != nil {
				return Outcome{Skipped: true, Reason: "a call in the trace blocks in package sync, which a replay cannot pause"}
			}
			if t.Waiting != nil {
				return Outcome{Skipped: true, Reason: "a call in the trace waits for a mutex, which a replay cannot pause"}
			}
		}
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		return Outcome{Skipped: true, Reason: "the go command was not found"}
	}
	dir, err := os.MkdirTemp("", "tla-go-replay-")
	if err != nil {
		return Outcome{Skipped: true, Reason: err.Error()}
	}
	defer os.RemoveAll(dir)
	src, err := harness(m, in, res)
	if err != nil {
		return Outcome{Skipped: true, Reason: err.Error()}
	}
	if err := writeModule(dir, m, src); err != nil {
		return Outcome{Skipped: true, Reason: err.Error()}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off", "GOTOOLCHAIN=local", "GOPROXY=off")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	out := stdout.String()
	if runErr != nil && !strings.Contains(out, marker+"S\n") {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 400 {
			msg = msg[:400] + "..."
		}
		return Outcome{Skipped: true, Reason: "the model did not build as a program: " + msg}
	}
	return compare(m, res, out, stderr.String())
}

// writeModule writes a program that runs the model with the harness src. Both
// are in a package named like the model's, since Go's messages name types
// with their package.
func writeModule(dir string, m *model.Model, src string) error {
	name := m.Pkg.Name()
	pkg := "model/" + name + "/"
	if name == "main" {
		pkg = ""
	}
	files := map[string]string{
		"go.mod":                      "module tlagoreplay\n\ngo 1.22\n\nrequire github.com/hunghg255/tla-go v0.0.0\n\nreplace github.com/hunghg255/tla-go => ./tlamod\n",
		"tlamod/go.mod":               "module github.com/hunghg255/tla-go\n\ngo 1.22\n",
		"tlamod/tla/tla.go":           tla.Source,
		"tlamod/tlaclock/tlaclock.go": clockSource,
		"main.go":                     "package main\n\nimport model \"tlagoreplay/model/" + name + "\"\n\nfunc main() { model.TlaReplayMain() }\n",
		pkg + "zz_tla_replay.go":      strings.Replace(src, "package main", "package "+name, 1),
	}
	renamed := func(f *ast.File, from, to string) {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Name.Name == from {
				fd.Name.Name = to
			}
		}
	}
	if name == "main" { // cannot be imported
		delete(files, "main.go")
		files[pkg+"main.go"] = "package main\n\nfunc main() { TlaReplayMain() }\n"
	}
	for i, f := range m.Files {
		if name == "main" {
			renamed(f, "main", "tlaGoOriginalMain")
		}
		undo := useClock(m, f)
		var buf bytes.Buffer
		err := format.Node(&buf, m.Fset, f)
		// put the names back: the model is still used afterwards
		undo()
		renamed(f, "tlaGoOriginalMain", "main")
		if err != nil {
			return err
		}
		files[fmt.Sprintf("%smodel_%d.go", pkg, i)] = buf.String()
	}
	for name, text := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// useClock points the file's calls of time.Now, Since, Until and Sleep at
// the replay's clock, which moves only where the trace lets time pass. It
// returns how to undo that: the model is still used afterwards.
func useClock(m *model.Model, f *ast.File) func() {
	var renamed []*ast.Ident
	timeName := ""
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		pkg, ok := m.Info.Uses[id].(*types.PkgName)
		if !ok || pkg.Imported().Path() != "time" {
			return true
		}
		switch sel.Sel.Name {
		case "Now", "Since", "Until", "Sleep":
			timeName = id.Name
			renamed = append(renamed, id)
		}
		return true
	})
	if len(renamed) == 0 {
		return func() {}
	}
	for _, id := range renamed {
		id.Name = "tlaclock"
	}
	decls := f.Decls
	imp := &ast.GenDecl{Tok: token.IMPORT, Specs: []ast.Spec{&ast.ImportSpec{
		Path: &ast.BasicLit{Kind: token.STRING, Value: strconv.Quote("github.com/hunghg255/tla-go/tlaclock")}}}}
	// keep package time used, whatever else the file does with it
	keep := &ast.GenDecl{Tok: token.VAR, Specs: []ast.Spec{&ast.ValueSpec{
		Names: []*ast.Ident{ast.NewIdent("_")},
		Type:  &ast.SelectorExpr{X: ast.NewIdent(timeName), Sel: ast.NewIdent("Duration")}}}}
	f.Decls = append(append([]ast.Decl{imp}, decls...), keep)
	return func() {
		for _, id := range renamed {
			id.Name = timeName
		}
		f.Decls = decls
	}
}

// clockSource is the replay's clock: the checker's, moved by the trace.
const clockSource = `// Package tlaclock is tla-go's logical clock for a replay.
package tlaclock

import "time"

var (
	now   = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	sleep func()
)

func Now() time.Time                  { return now }
func Since(t time.Time) time.Duration { return now.Sub(t) }
func Until(t time.Time) time.Duration { return t.Sub(now) }

// Sleep pauses the call, as tla.Yield does; the trace resumes it once its
// time has come.
func Sleep(d time.Duration) {
	if d > 0 && sleep != nil {
		sleep()
	}
}

func Advance(d time.Duration) { now = now.Add(d) }
func SetSleep(f func())        { sleep = f }
`

// ---- the generated main ----

func harness(m *model.Model, in *interp.Interp, res *check.Result) (string, error) {
	qual := types.RelativeTo(m.Pkg)
	var b strings.Builder
	b.WriteString(header)
	b.WriteString("func tlaReplay() {\n\ttlaruntime.SetScheduler(tlaYield)\n\ttlaclock.SetSleep(tlaYield)\n")
	// //tla:any variables start from the trace's first state.
	for _, v := range m.Vars {
		if v.IsAny {
			lit, err := goLiteral(res.Trace[0].State.Globals[v.Index], v.Obj.Type(), qual)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&b, "\t%s = %s\n", v.Name, lit)
		}
	}
	b.WriteString("\ttlaDump()\n")
	call := func(c *interp.Call) (string, error) {
		if c.Tick {
			return fmt.Sprintf("\ttlaclock.Advance(%d)\n\ttlaEmit(\"E tick\")\n", int64(in.ClockStep())), nil
		}
		a := m.Actions[c.Action]
		var args []string
		for i, p := range a.Params {
			lit, err := goLiteral(c.Args[i], p.Type, qual)
			if err != nil {
				return "", err
			}
			args = append(args, lit)
		}
		if c.Resume {
			return fmt.Sprintf("\ttlaResume(%d)\n", c.TaskID), nil
		}
		return fmt.Sprintf("\ttlaStart(%d, func() { %s(%s) })\n", c.TaskID, a.Name, strings.Join(args, ", ")), nil
	}
	for _, st := range res.Trace[1:] {
		if st.Call == nil {
			return "", errors.New("the trace does not say which calls it made")
		}
		line, err := call(st.Call)
		if err != nil {
			return "", err
		}
		b.WriteString(line)
		b.WriteString("\ttlaDump()\n")
	}
	if res.FailedCall != nil {
		line, err := call(res.FailedCall)
		if err != nil {
			return "", err
		}
		b.WriteString(line)
	} else if res.Kind == check.InvariantViolated || res.Kind == check.RuntimeError {
		if isInvariant(m, res.Name) {
			fmt.Fprintf(&b, "\ttlaRule(%q, func() bool { return %s() })\n", res.Name, res.Name)
		}
	}
	b.WriteString("}\n\nfunc tlaDump() {\n\ttlaEmit(\"S\")\n")
	for _, v := range m.Vars {
		fmt.Fprintf(&b, "\ttlaEmit(\"V %s = \" + tlaFormat(&%s))\n", v.Name, v.Name)
	}
	b.WriteString("}\n")
	b.WriteString(runtimeSource)
	src, err := format.Source([]byte(b.String()))
	if err != nil {
		return "", fmt.Errorf("generating the replay: %v", err)
	}
	return string(src), nil
}

// goLiteral writes a value as Go source of type t.
func goLiteral(v interp.Value, t types.Type, qual types.Qualifier) (string, error) {
	tname := types.TypeString(t, qual)
	switch v := v.(type) {
	case int64, uint64:
		return fmt.Sprintf("%s(%d)", tname, v), nil
	case float64:
		return fmt.Sprintf("%s(%v)", tname, v), nil
	case bool:
		if _, named := t.(*types.Named); named {
			return fmt.Sprintf("%s(%t)", tname, v), nil
		}
		return strconv.FormatBool(v), nil
	case string:
		return fmt.Sprintf("%s(%s)", tname, strconv.Quote(v)), nil
	case interp.Nil:
		return "nil", nil
	case interp.IfaceVal:
		return goLiteral(v.Val, v.T.Type, qual)
	case interp.SliceVal:
		if v.Arr == nil {
			return "nil", nil
		}
		st := t.Underlying().(*types.Slice)
		var parts []string
		for _, e := range interp.SliceElems(v) {
			s, err := goLiteral(e, st.Elem(), qual)
			if err != nil {
				return "", err
			}
			parts = append(parts, s)
		}
		return tname + "{" + strings.Join(parts, ", ") + "}", nil
	case *interp.ArrayVal:
		at := t.Underlying().(*types.Array)
		var parts []string
		for _, e := range v.Elems {
			s, err := goLiteral(e, at.Elem(), qual)
			if err != nil {
				return "", err
			}
			parts = append(parts, s)
		}
		return tname + "{" + strings.Join(parts, ", ") + "}", nil
	case *interp.MapObj:
		if v == nil {
			return "nil", nil
		}
		mt := t.Underlying().(*types.Map)
		var parts []string
		for _, e := range v.SortedEntries() {
			k, err := goLiteral(e.Key, mt.Key(), qual)
			if err != nil {
				return "", err
			}
			val, err := goLiteral(e.Val, mt.Elem(), qual)
			if err != nil {
				return "", err
			}
			parts = append(parts, k+": "+val)
		}
		return tname + "{" + strings.Join(parts, ", ") + "}", nil
	case *interp.StructVal:
		st := t.Underlying().(*types.Struct)
		var parts []string
		for i, f := range v.Fields {
			s, err := goLiteral(f, st.Field(i).Type(), qual)
			if err != nil {
				return "", err
			}
			parts = append(parts, st.Field(i).Name()+": "+s)
		}
		return tname + "{" + strings.Join(parts, ", ") + "}", nil
	case interp.PtrVal:
		if v.Target == nil {
			return "nil", nil
		}
		s, err := goLiteral(v.Target, t.Underlying().(*types.Pointer).Elem(), qual)
		return "&" + s, err
	}
	return "", fmt.Errorf("cannot write %s as Go", interp.Format(v))
}

// ---- comparing ----

func compare(m *model.Model, res *check.Result, out, stderr string) Outcome {
	type state struct {
		vars  map[string]string
		event string
	}
	var states []*state
	var events []string
	rule := ""
	for _, line := range strings.Split(out, "\n") {
		var ok bool
		if line, ok = strings.CutPrefix(line, marker); !ok {
			continue
		}
		switch {
		case line == "S":
			states = append(states, &state{vars: map[string]string{}})
		case strings.HasPrefix(line, "V "):
			name, value, _ := strings.Cut(strings.TrimPrefix(line, "V "), " = ")
			states[len(states)-1].vars[name] = value
		case strings.HasPrefix(line, "E "):
			events = append(events, strings.TrimPrefix(line, "E "))
		case strings.HasPrefix(line, "R "):
			rule = strings.TrimPrefix(line, "R ")
		}
	}
	for k, st := range res.Trace {
		if k >= len(states) {
			return Outcome{Reason: fmt.Sprintf("the program stopped before state %d%s", k+1, crash(stderr))}
		}
		for i, v := range m.Vars {
			want := interp.Format(st.State.Globals[i])
			if got := states[k].vars[v.Name]; got != want {
				return Outcome{Reason: fmt.Sprintf("at state %d, the model has %s = %s but the compiled code has %s", k+1, v.Name, want, got)}
			}
		}
		if k == 0 {
			continue
		}
		want := "done"
		if st.Call.Tick {
			want = "tick"
		}
		if c := st.Call; c.TaskID != 0 {
			for _, t := range st.State.Tasks {
				if t.ID == c.TaskID {
					want = "yield"
				}
			}
		}
		if got := events[k-1]; got != want {
			return Outcome{Reason: fmt.Sprintf("step %d (%s) should end with %q, but the compiled code's call ended with %q", k+1, st.Label, want, got)}
		}
	}
	switch {
	case res.FailedCall != nil:
		got := ""
		if len(events) >= len(res.Trace) {
			got = events[len(res.Trace)-1]
		}
		if !strings.HasPrefix(got, "panic") && !strings.Contains(stderr, "fatal error") {
			return Outcome{Reason: fmt.Sprintf("%s should fail, but in the compiled code it ended with %q", res.FailedLabel, got)}
		}
	case res.Kind == check.InvariantViolated:
		if rule != res.Name+" false" {
			return Outcome{Reason: fmt.Sprintf("the rule %s should return false; the compiled code gives %q", res.Name, rule)}
		}
	case res.Kind == check.RuntimeError && isInvariant(m, res.Name):
		if !strings.HasPrefix(rule, res.Name+" panic") {
			return Outcome{Reason: fmt.Sprintf("the rule %s should fail; the compiled code gives %q", res.Name, rule)}
		}
	}
	return Outcome{Agrees: true}
}

func crash(stderr string) string {
	if i := strings.Index(stderr, "fatal error"); i >= 0 {
		line, _, _ := strings.Cut(stderr[i:], "\n")
		return " (" + line + ")"
	}
	return ""
}

func isInvariant(m *model.Model, name string) bool {
	for _, r := range m.Invariants {
		if r.Name == name && name != "" {
			return true
		}
	}
	return false
}

// marker starts every line the harness prints, so the model's own output
// is ignored.
const marker = "\x00tla-go "

const header = `package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	tlaruntime "github.com/hunghg255/tla-go/tla"
	"github.com/hunghg255/tla-go/tlaclock"
)

func TlaReplayMain() { tlaReplay() }

`

const runtimeSource = `
type tlaTask struct{ resume chan struct{} }

var (
	tlaTasks  = map[int]*tlaTask{}
	tlaCur    *tlaTask
	tlaEvents = make(chan string)
	_         = errors.New
)

func tlaEmit(s string) { os.Stdout.WriteString("\x00tla-go " + s + "\n") }

func tlaYield() {
	t := tlaCur
	tlaEvents <- "yield"
	<-t.resume
}

func tlaStart(id int, f func()) {
	t := &tlaTask{resume: make(chan struct{})}
	tlaTasks[id] = t
	tlaCur = t
	go func() {
		defer func() {
			if r := recover(); r != nil {
				tlaEvents <- fmt.Sprint("panic: ", r)
				return
			}
			tlaEvents <- "done"
		}()
		f()
	}()
	tlaWait(id)
}

func tlaResume(id int) {
	t := tlaTasks[id]
	tlaCur = t
	t.resume <- struct{}{}
	tlaWait(id)
}

func tlaWait(id int) {
	ev := <-tlaEvents
	tlaEmit("E " + strings.ReplaceAll(ev, "\n", " "))
	if ev != "yield" {
		delete(tlaTasks, id)
	}
}

func tlaRule(name string, f func() bool) {
	defer func() {
		if r := recover(); r != nil {
			tlaEmit(fmt.Sprint("R ", name, " panic: ", r))
		}
	}()
	tlaEmit(fmt.Sprint("R ", name, " ", f()))
}

var tlaMutexType = reflect.TypeOf(sync.Mutex{})
var tlaRWMutexType = reflect.TypeOf(sync.RWMutex{})

func tlaFormat(p any) string {
	var b strings.Builder
	tlaFmt(&b, reflect.ValueOf(p).Elem())
	return b.String()
}

var tlaEpoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// tlaPath holds the pointers, maps and slices being printed: a value that
// leads back to itself prints "..." there.
var tlaPath []any

type tlaRef struct {
	t   reflect.Type
	p   uintptr
	len int
}

func tlaInside(b *strings.Builder, v reflect.Value, print func()) {
	key := tlaRef{t: v.Type(), p: v.Pointer()}
	if v.Kind() == reflect.Slice {
		key.len = v.Len()
	}
	for _, k := range tlaPath {
		if k == key {
			b.WriteString("...")
			return
		}
	}
	tlaPath = append(tlaPath, key)
	print()
	tlaPath = tlaPath[:len(tlaPath)-1]
}

func tlaFmt(b *strings.Builder, v reflect.Value) {
	if v.Type() == reflect.TypeOf(time.Time{}) {
		t := v.Interface().(time.Time)
		switch d := t.Sub(tlaEpoch); {
		case t.IsZero():
			b.WriteString("time.Time{}")
		case d < 0:
			b.WriteString("start" + d.String())
		default:
			b.WriteString("start+" + d.String())
		}
		return
	}
	if v.Type() == tlaMutexType {
		m := v.Addr().Interface().(*sync.Mutex)
		if m.TryLock() {
			m.Unlock()
			b.WriteString("unlocked")
		} else {
			b.WriteString("locked")
		}
		return
	}
	if v.Type() == tlaRWMutexType {
		// sync.RWMutex's own counters, read as the interpreter prints them
		const maxReaders = 1 << 30
		rc := int(v.FieldByName("readerCount").FieldByName("v").Int())
		wait := int(v.FieldByName("readerWait").FieldByName("v").Int())
		held := rc < 0
		if held {
			rc += maxReaders
		}
		readers := strconv.Itoa(rc) + " readers"
		if rc == 1 {
			readers = "1 reader"
		}
		// A replayed trace has no blocked call, so no reader waits.
		switch {
		case held && wait == 0:
			b.WriteString("write-locked")
		case held:
			b.WriteString("rwmutex(" + readers + ", a writer waiting)")
		case rc > 0:
			b.WriteString("rwmutex(" + readers + ")")
		default:
			b.WriteString("unlocked")
		}
		return
	}
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		b.WriteString(strconv.FormatInt(v.Int(), 10))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		b.WriteString(strconv.FormatUint(v.Uint(), 10))
	case reflect.Float32, reflect.Float64:
		f := v.Float()
		if f == math.Trunc(f) && math.Abs(f) < 1e15 {
			b.WriteString(strconv.FormatFloat(f, 'f', 1, 64))
		} else {
			b.WriteString(strconv.FormatFloat(f, 'g', -1, 64))
		}
	case reflect.Bool:
		b.WriteString(strconv.FormatBool(v.Bool()))
	case reflect.String:
		b.WriteString(strconv.Quote(v.String()))
	case reflect.Slice:
		if v.Len() == 0 {
			b.WriteString("nil")
			return
		}
		b.WriteString("[")
		tlaInside(b, v, func() { tlaList(b, v) })
		b.WriteString("]")
	case reflect.Array:
		b.WriteString("[")
		tlaList(b, v)
		b.WriteString("]")
	case reflect.Map:
		if v.IsNil() {
			b.WriteString("nil")
			return
		}
		keys := v.MapKeys()
		sort.Slice(keys, func(i, j int) bool { return tlaLess(keys[i], keys[j]) })
		b.WriteString("{")
		tlaInside(b, v, func() {
			var parts []string
			byText := false
			for _, k := range keys {
				var p strings.Builder
				tlaFmt(&p, k)
				p.WriteString(": ")
				e := reflect.New(v.Type().Elem()).Elem() // addressable, to read locks and unexported fields
				e.Set(v.MapIndex(k))
				tlaFmt(&p, e)
				parts = append(parts, p.String())
				byText = byText || tlaHoldsPointer(k)
			}
			if byText {
				sort.Strings(parts)
			}
			b.WriteString(strings.Join(parts, ", "))
		})
		b.WriteString("}")
	case reflect.Struct:
		b.WriteString(tlaTypeName(v.Type()))
		b.WriteString("{")
		for i := 0; i < v.NumField(); i++ {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(v.Type().Field(i).Name)
			b.WriteString(": ")
			f := v.Field(i)
			if !f.CanInterface() && f.CanAddr() {
				f = reflect.NewAt(f.Type(), f.Addr().UnsafePointer()).Elem()
			}
			tlaFmt(b, f)
		}
		b.WriteString("}")
	case reflect.Pointer:
		if v.IsNil() {
			b.WriteString("nil")
			return
		}
		b.WriteString("&")
		tlaInside(b, v, func() { tlaFmt(b, v.Elem()) })
	case reflect.Interface:
		if v.IsNil() {
			b.WriteString("nil")
			return
		}
		e := reflect.New(v.Elem().Type()).Elem() // addressable, to read unexported fields
		e.Set(v.Elem())
		t := e.Type()
		if t.Kind() == reflect.Pointer {
			switch t.Elem().PkgPath() {
			case "errors", "fmt", "strconv", "runtime": // made by errors.New and the like
				b.WriteString("error(" + strconv.Quote(e.Interface().(error).Error()) + ")")
				return
			}
			if e.IsNil() && t.Elem().Name() != "" {
				b.WriteString("(*" + tlaTypeName(t.Elem()) + ")(nil)")
				return
			}
		}
		if t.PkgPath() == "runtime" { // recovered
			b.WriteString("error(" + strconv.Quote(e.Interface().(error).Error()) + ")")
			return
		}
		switch t {
		case reflect.TypeOf(0), reflect.TypeOf(""), reflect.TypeOf(false), reflect.TypeOf(0.0):
			tlaFmt(b, e)
			return
		}
		switch k := t.Kind(); {
		case k >= reflect.Bool && k <= reflect.Float64, k == reflect.String: // int64(3) is not 3
			b.WriteString(tlaTypeName(t) + "(")
			tlaFmt(b, e)
			b.WriteString(")")
		default:
			tlaFmt(b, e)
		}
	case reflect.Func:
		if v.IsNil() {
			b.WriteString("nil")
			return
		}
		b.WriteString("func " + tlaFuncName(runtime.FuncForPC(v.Pointer()).Name()))
	default:
		fmt.Fprintf(b, "%v", v)
	}
}

// tlaTypeName is a type's name without type arguments: Stack for Stack[int].
func tlaTypeName(t reflect.Type) string {
	name, _, _ := strings.Cut(t.Name(), "[")
	return name
}

var tlaLiteralName = regexp.MustCompile("(^glob\\.)|(\\.func[0-9]+(\\.[0-9]+)*$)")

// tlaFuncName turns the compiler's name of a function into the trace's:
// m.F is F, m.(*T).M-fm (a method value) is (*T).M, and a function
// literal (main.F.func1, main.glob..func1) is literal.
func tlaFuncName(name string) string {
	name = strings.ReplaceAll(name, "[...]", "")
	if after, ok := strings.CutPrefix(name, "tlagoreplay/model/"); ok {
		_, name, _ = strings.Cut(after, ".")
	}
	name = strings.TrimPrefix(name, "main.")
	if strings.HasPrefix(name, "go:interface") {
		return "interface" + strings.TrimSuffix(name[strings.LastIndex(name, "."):], "-fm")
	}
	if m, ok := strings.CutSuffix(name, "-fm"); ok {
		return m
	}
	if tlaLiteralName.MatchString(name) {
		return "literal"
	}
	return name
}

func tlaList(b *strings.Builder, v reflect.Value) {
	for i := 0; i < v.Len(); i++ {
		if i > 0 {
			b.WriteString(", ")
		}
		tlaFmt(b, v.Index(i))
	}
}

// tlaHoldsPointer reports whether a map key is, or has inside it, a pointer
// or an interface: such keys have no order, so a trace sorts their text.
func tlaHoldsPointer(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		return true
	case reflect.Struct:
		if v.Type() == reflect.TypeOf(time.Time{}) {
			return false
		}
		for i := 0; i < v.NumField(); i++ {
			if tlaHoldsPointer(v.Field(i)) {
				return true
			}
		}
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if tlaHoldsPointer(v.Index(i)) {
				return true
			}
		}
	}
	return false
}

func tlaLess(a, b reflect.Value) bool {
	switch a.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return a.Int() < b.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return a.Uint() < b.Uint()
	case reflect.Float32, reflect.Float64:
		return a.Float() < b.Float()
	case reflect.String:
		return a.String() < b.String()
	case reflect.Bool:
		return !a.Bool() && b.Bool()
	case reflect.Struct:
		for i := 0; i < a.NumField(); i++ {
			if x, y := a.Field(i), b.Field(i); tlaLess(x, y) || tlaLess(y, x) {
				return tlaLess(x, y)
			}
		}
		return false
	case reflect.Array:
		for i := 0; i < a.Len(); i++ {
			if x, y := a.Index(i), b.Index(i); tlaLess(x, y) || tlaLess(y, x) {
				return tlaLess(x, y)
			}
		}
		return false
	}
	var x, y strings.Builder
	tlaFmt(&x, a)
	tlaFmt(&y, b)
	return x.String() < y.String()
}
`
