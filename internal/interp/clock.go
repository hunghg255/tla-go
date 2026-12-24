package interp

import (
	"go/ast"
	"go/types"
	"strconv"
	"strings"
	"time"
)

// Logical time. A model that uses package time has a clock in its state:
// time.Now() is Epoch plus the clock's steps times Options.ClockStep, and
// the clock moves only in a "time passes" step, at most
// Options.MaxClockSteps times. Code takes no time to run, so a deadline
// passes only when the checker lets time pass, and it tries that between
// any two steps.

// Epoch is the time the clock starts at, as in tla-py.
var Epoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// TimeVal is a time.Time. Its methods are the time package's own, run on
// the logical clock's times (UTC, with no monotonic reading).
type TimeVal struct{ T time.Time }

// FormatTime prints a time as the trace shows it: time.Time{} for the zero
// time, else its distance from Epoch, as in start+2s.
func FormatTime(t time.Time) string {
	if t.IsZero() {
		return "time.Time{}"
	}
	d := t.Sub(Epoch)
	if d < 0 {
		return "start" + d.String()
	}
	return "start+" + d.String()
}

// now is the clock's time in the state the interpreter is running.
func (in *Interp) now() time.Time {
	return Epoch.Add(time.Duration(in.clock) * in.opts.ClockStep)
}

// ClockStep is how far one "time passes" step moves the clock.
func (in *Interp) ClockStep() time.Duration { return in.opts.ClockStep }

// MaxClockSteps is how often time may pass in one behavior.
func (in *Interp) MaxClockSteps() int { return in.opts.MaxClockSteps }

// Now is the clock's time in s.
func (in *Interp) Now(s *State) time.Time {
	return Epoch.Add(time.Duration(s.Clock) * in.opts.ClockStep)
}

// Ticks lets time pass in s, once per order in which timers that expire
// together can fire.
func (in *Interp) Ticks(s *State) []Branch {
	return in.branches(func() (*Step, error) { return in.passTime(s) })
}

// TickWith lets time pass with the choices a schedule gives.
func (in *Interp) TickWith(s *State, choices []int) (*Step, error) {
	return in.with(choices, func() (*Step, error) { return in.passTime(s) })
}

// passTime moves the clock one step, and fires the timers that expired for
// the calls blocked on them.
func (in *Interp) passTime(s *State) (step *Step, err error) {
	if in.m.TimeUse == nil || s.Clock >= in.opts.MaxClockSteps {
		return nil, ErrNotEnabled
	}
	defer in.catch(&err)
	next, same := clone(s)
	next.Clock++
	in.globals, in.cur, in.old, in.steps, in.once = next.Globals, next, nil, 0, nil
	in.clock = next.Clock
	in.fireTimers(in.now())
	label := "time passes to " + FormatTime(in.Now(next))
	return &Step{Next: next, same: same, Label: label, Key: "time passes", Action: -1, Call: &Call{Tick: true}}, nil
}

// sleepUntil reads a call of time.Sleep: the time the task may go on at,
// and whether it pauses at all (Go returns at once for d <= 0).
func (in *Interp) sleepUntil(call *ast.CallExpr, sc *Scope) (time.Time, bool) {
	d := time.Duration(in.evalInt(call.Args[0], sc))
	if d <= 0 {
		return time.Time{}, false
	}
	return in.now().Add(d), true
}

// isTimeSleep reports whether call is time.Sleep(d).
func (in *Interp) isTimeSleep(call *ast.CallExpr) bool {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Sleep" {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	pkg, ok := in.m.Info.Uses[id].(*types.PkgName)
	return ok && pkg.Imported().Path() == "time"
}

func timeArg(v Value) time.Time { return v.(TimeVal).T }

func durArg(v Value) time.Duration { return time.Duration(v.(int64)) }

// timeLibrary runs a function of package time, or a method of time.Time
// or time.Duration (the receiver first in a).
func (in *Interp) timeLibrary(call *ast.CallExpr, name string, a []Value) (Value, bool) {
	switch name {
	case "time.Now":
		return TimeVal{in.now()}, true
	case "time.Since":
		return int64(in.now().Sub(timeArg(a[0]))), true
	case "time.Until":
		return int64(timeArg(a[0]).Sub(in.now())), true
	case "time.Sleep":
		in.unsupported(call, "time.Sleep can only be a statement of its own in an action, not inside a helper function or a rule")

	case "time.Time.Add":
		return TimeVal{timeArg(a[0]).Add(durArg(a[1]))}, true
	case "time.Time.Sub":
		return int64(timeArg(a[0]).Sub(timeArg(a[1]))), true
	case "time.Time.Before":
		return timeArg(a[0]).Before(timeArg(a[1])), true
	case "time.Time.After":
		return timeArg(a[0]).After(timeArg(a[1])), true
	case "time.Time.Equal":
		return timeArg(a[0]).Equal(timeArg(a[1])), true
	case "time.Time.Compare":
		return int64(timeArg(a[0]).Compare(timeArg(a[1]))), true
	case "time.Time.IsZero":
		return timeArg(a[0]).IsZero(), true
	case "time.Time.Unix":
		return timeArg(a[0]).Unix(), true
	case "time.Time.UnixMilli":
		return timeArg(a[0]).UnixMilli(), true
	case "time.Time.UnixNano":
		return timeArg(a[0]).UnixNano(), true
	case "time.Time.Truncate":
		return TimeVal{timeArg(a[0]).Truncate(durArg(a[1]))}, true
	case "time.Time.Round":
		return TimeVal{timeArg(a[0]).Round(durArg(a[1]))}, true
	case "time.Time.String":
		return timeArg(a[0]).String(), true

	case "time.Duration.Seconds":
		return durArg(a[0]).Seconds(), true
	case "time.Duration.Minutes":
		return durArg(a[0]).Minutes(), true
	case "time.Duration.Hours":
		return durArg(a[0]).Hours(), true
	case "time.Duration.Milliseconds":
		return durArg(a[0]).Milliseconds(), true
	case "time.Duration.Microseconds":
		return durArg(a[0]).Microseconds(), true
	case "time.Duration.Nanoseconds":
		return durArg(a[0]).Nanoseconds(), true
	case "time.Duration.String":
		return durArg(a[0]).String(), true
	case "time.Duration.Truncate":
		return int64(durArg(a[0]).Truncate(durArg(a[1]))), true
	case "time.Duration.Round":
		return int64(durArg(a[0]).Round(durArg(a[1]))), true
	case "time.Duration.Abs":
		return int64(durArg(a[0]).Abs()), true
	}
	if strings.HasPrefix(name, "time.") {
		in.unsupported(call, "%s (tla-go runs time.Now, Since, Until, Sleep and the plain methods of Time and Duration on its clock)", name)
	}
	return nil, false
}

// writeTimeKey writes a time as a map key or for ordering.
func writeTimeKey(b *strings.Builder, t time.Time) {
	b.WriteString("t")
	b.WriteString(strconv.FormatInt(t.Unix(), 10))
	b.WriteString(".")
	b.WriteString(strconv.FormatInt(int64(t.Nanosecond()), 10))
}
