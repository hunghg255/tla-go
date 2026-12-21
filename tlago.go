// Package tlago runs tla-go from Go: check a model, run one schedule, or
// translate a model to TLA+, and read the result as Go values instead of
// text. The command line is in cmd/tla-go; models import the tla package.
//
//	res, err := tlago.Check([]string{"bank.go"}, tlago.Options{})
//	if err != nil {
//		log.Fatal(err)
//	}
//	fmt.Println(res.Status, res.Rule) // invariant-violation NoOverdraft
//	for _, step := range res.Trace {
//		fmt.Println(step.Action, step.State["balances"])
//	}
//
// Check runs the native engine only. The command line also cross-checks
// with TLC (--engine tlc) and replays counterexamples on the compiled code;
// Replay does the latter here.
package tlago

import (
	"errors"
	"fmt"
	"strings"

	"github.com/hunghg255/tla-go/internal/check"
	"github.com/hunghg255/tla-go/internal/interp"
	"github.com/hunghg255/tla-go/internal/model"
	"github.com/hunghg255/tla-go/internal/replay"
	"github.com/hunghg255/tla-go/internal/tlagen"
	"time"
)

// Options of a check. The zero value is the command line's defaults.
type Options struct {
	MaxStates     int      // stop after this many distinct states (default 1,000,000)
	MaxTasks      int      // calls in flight at once (default 2)
	MaxLen        int      // longest slice or map tried (default 2)
	IntMin        int64    // ints tried for int parameters: IntMin..IntMax (default -3..3; 0..0 means the default)
	IntMax        int64    //
	Strings       []string // strings tried (default "", "a", "b")
	CheckDeadlock bool     // fail on a state where no action changes anything
	StrictPanics  bool     // fail on panics the model raises itself
	Expect        []string // error variables a panic may carry without failing, with StrictPanics

	// The logical clock of a model that reads it (time.Now, Sleep): each "time
	// passes" step moves it ClockStep (default 1s), at most MaxClockSteps
	// times in a behavior (0 means the default, 3; below 0, never).
	ClockStep     time.Duration
	MaxClockSteps int
	FairClock     bool // time passing is weakly fair, for properties
}

func (o Options) check() check.Options {
	return check.Options{
		MaxStates: o.MaxStates, MaxTasks: o.MaxTasks, CheckDeadlock: o.CheckDeadlock,
		StrictPanics: o.StrictPanics, Expect: o.Expect, FairClock: o.FairClock,
		Interp: interp.Options{IntMin: o.IntMin, IntMax: o.IntMax, Strings: o.Strings, MaxLen: o.MaxLen,
			ClockStep: o.ClockStep, MaxClockSteps: o.MaxClockSteps},
	}
}

// Status is the verdict of a check.
type Status string

const (
	Pass              Status = "pass"
	InvariantViolated Status = "invariant-violation" // a rule returned false
	StepRuleViolated  Status = "step-rule-violation" // a //tla:always rule returned false
	RuntimeError      Status = "runtime-error"       // a call or a rule crashed (index out of range, nil map...)
	Panicked          Status = "panic"               // with StrictPanics: a call panicked
	Deadlock          Status = "deadlock"            // with CheckDeadlock
	PropertyViolated  Status = "property-violation"  // a property about the future broke
	MaxStates         Status = "max-states"          // the search stopped at MaxStates
	Unsupported       Status = "unsupported"         // the model uses Go tla-go cannot run
)

var statuses = map[check.Kind]Status{
	check.Pass: Pass, check.InvariantViolated: InvariantViolated, check.StepRuleViolated: StepRuleViolated,
	check.RuntimeError: RuntimeError, check.Panicked: Panicked, check.Deadlock: Deadlock,
	check.PropertyViolated: PropertyViolated, check.MaxStates: MaxStates, check.Unsupported: Unsupported,
}

// Step is one state of a trace and the call that led to it.
type Step struct {
	Action string            // the action's name; "" for the initial state
	Label  string            // as printed: "Transfer(\"alice\", \"bob\", -3)", "Buy() resumes [task 1]"
	State  map[string]string // each variable's value, formatted as the trace prints it
	Tasks  []string          // the calls in flight ("Buy() [task 1] paused at line 11") and //tla:max_calls counts
	Time   string            // the logical clock, as "start+2s"; "" if the model has none
}

// Result of a check.
type Result struct {
	Status   Status
	Rule     string // the rule or property that broke, if any
	Message  string // the first line the command line prints
	Trace    []Step // the shortest trace to the error; for a property, it ends in a loop
	LoopTo   int    // property violations: the trace goes back to this state (1-based), or 0
	Stutter  bool   // property violations: the trace ends by doing nothing forever
	Failed   string // the call that crashed after the trace, if any
	Schedule string // the trace as a schedule for Replay and --replay; "" for property violations
	ExitCode int    // the command line's exit code for this verdict

	Generated, Distinct, Depth int // the search's counts
}

// Check model-checks the model in paths (Go files of one package, or a
// directory) with the native engine. The error is for a model that does not
// load or type-check.
func Check(paths []string, opts Options) (*Result, error) {
	m, err := load(paths, opts)
	if err != nil {
		return nil, err
	}
	c := check.New(m, opts.check())
	return result(m, c, c.Run()), nil
}

// Run runs one schedule, such as "Increment(); Increment(); resume 1",
// checking the rules after each step, then runs the same calls on the
// compiled Go code (when the go command is installed) and returns an error
// if the code does not reach the same states.
func Run(paths []string, schedule string, opts Options) (*Result, error) {
	m, err := load(paths, opts)
	if err != nil {
		return nil, err
	}
	c := check.New(m, opts.check())
	res, err := c.RunSchedule(schedule)
	if err != nil {
		return nil, err
	}
	out := result(m, c, res)
	if res.Kind != check.PropertyViolated && len(res.Trace) > 0 {
		if r := replay.Replay(m, c.Interp(), res); !r.Skipped && !r.Agrees {
			return out, errors.New("the compiled Go code does not follow the schedule: " + r.Reason)
		}
	}
	return out, nil
}

// TLA translates the model to a TLA+ module and its TLC configuration.
func TLA(paths []string, opts Options) (module, config string, err error) {
	m, err := load(paths, opts)
	if err != nil {
		return "", "", err
	}
	o := opts.check()
	if o.MaxTasks == 0 {
		o.MaxTasks = 2
	}
	out, err := tlagen.Generate(m, interp.New(m, o.Interp), tlagen.Options{MaxTasks: o.MaxTasks, CheckDeadlock: o.CheckDeadlock})
	if err != nil {
		return "", "", err
	}
	return out.Module, out.Config, nil
}

func load(paths []string, opts Options) (*model.Model, error) {
	m, err := model.Load(paths...)
	if err != nil {
		return nil, err
	}
	for _, e := range opts.Expect {
		if err := m.CheckExpected(e); err != nil {
			return nil, fmt.Errorf("Expect: %v", err)
		}
	}
	return m, nil
}

func result(m *model.Model, c *check.Checker, res *check.Result) *Result {
	out := &Result{
		Status: statuses[res.Kind], Rule: res.Name, Message: res.Message,
		LoopTo: res.LoopTo, Stutter: res.Stutter, Failed: res.FailedLabel,
		ExitCode: res.Kind.ExitCode(), Generated: res.Generated, Distinct: res.Distinct, Depth: res.Depth,
	}
	if res.Kind != check.PropertyViolated {
		out.Schedule = c.Schedule(res)
	}
	for _, st := range res.Trace {
		step := Step{Label: st.Label, State: map[string]string{}}
		if st.Call != nil && !st.Call.Tick {
			step.Action = m.Actions[st.Call.Action].Name
		}
		for i, v := range m.Vars {
			step.State[v.Name] = interp.Format(st.State.Globals[i])
		}
		if m.TimeUse != nil {
			step.Time = interp.FormatTime(c.Interp().Now(st.State))
		}
		for _, line := range strings.Split(check.FormatState(m, c.Interp(), st.State), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "(") && strings.HasSuffix(line, ")") {
				step.Tasks = append(step.Tasks, strings.TrimSuffix(strings.TrimPrefix(line, "("), ")"))
			}
		}
		out.Trace = append(out.Trace, step)
	}
	return out
}
