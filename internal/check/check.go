// Package check explores every state of a model breadth-first, checks the
// rules in each, and checks properties about the future on the state graph.
package check

import (
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"strings"
	"time"

	"github.com/hunghg255/tla-go/internal/interp"
	"github.com/hunghg255/tla-go/internal/model"
)

// Options of a check.
type Options struct {
	MaxStates     int      // stop after this many distinct states (default 1,000,000)
	MaxTasks      int      // calls in flight at once (default 2)
	CheckDeadlock bool     // fail on a state where no action changes anything
	StrictPanics  bool     // fail on panics the model raises itself
	Expect        []string // error variables any action's panic may carry, even with StrictPanics
	FairClock     bool     // "time passes" is weakly fair: a behavior does not stop while time can pass
	Interp        interp.Options
}

// Kind is the verdict of a check.
type Kind int

const (
	Pass Kind = iota
	InvariantViolated
	StepRuleViolated
	RuntimeError
	Panicked
	Deadlock
	PropertyViolated
	MaxStates
	Unsupported
)

// ExitCode returns the CLI exit code for a verdict, matching tla-py's.
func (k Kind) ExitCode() int {
	switch k {
	case Pass:
		return 0
	case MaxStates:
		return 2
	case Unsupported:
		return 3
	case Deadlock:
		return 11
	case PropertyViolated:
		return 13
	}
	return 12
}

// TraceStep is one state of a counterexample and the step that led to it.
type TraceStep struct {
	Label string
	State *interp.State
	Call  *interp.Call // nil for the initial state
}

// Result is what a check found.
type Result struct {
	Kind      Kind
	Name      string // the rule or property
	Message   string
	Trace     []TraceStep
	LoopTo    int    // liveness: 1-based state the behaviour loops back to (0: none)
	LoopLabel string // the step that closes the loop
	Stutter   bool   // liveness: the behaviour ends by stuttering forever

	FailedCall  *interp.Call // the call that crashed after the last state
	FailedLabel string
	Notes       []string // lines printed after the verdict: steps --replay skipped, hints

	Generated, Distinct, Queue, Depth int
	InitStates                        int
	Elapsed                           time.Duration
}

type edge struct {
	to    int32
	fair  model.Fairness // of the step: its action's, its goroutine's, or the clock's
	key   string
	label string
}

// Checker runs one model check.
type Checker struct {
	m    *model.Model
	in   *interp.Interp
	opts Options

	states []*interp.State
	parent []int32
	label  []string
	via    []*interp.Call
	depth  []int32
	seen   map[[16]byte]int32
	edges  [][]edge

	generated int
	initCount int
	changes   []bool            // by action: whether a step of its calls changed the state
	rank      func(int32) int32 // liveness: how far a state is from the start

	pendingCall *interp.Call // the call of the step being added
	notes       []string     // --replay: steps skipped
}

// New prepares a check.
func New(m *model.Model, opts Options) *Checker {
	if opts.MaxStates == 0 {
		opts.MaxStates = 1_000_000
	}
	if opts.MaxTasks == 0 {
		opts.MaxTasks = 2
	}
	return &Checker{m: m, in: interp.New(m, opts.Interp), opts: opts, seen: map[[16]byte]int32{}}
}

// Interp returns the interpreter the checker uses.
func (c *Checker) Interp() *interp.Interp { return c.in }

func (c *Checker) fingerprint(s *interp.State) [16]byte {
	h := fnv.New128a()
	h.Write(c.in.Encode(s))
	var out [16]byte
	copy(out[:], h.Sum(nil))
	return out
}

// trace rebuilds the path from an initial state to state i.
func (c *Checker) trace(i int32) []TraceStep {
	var out []TraceStep
	for ; i >= 0; i = c.parent[i] {
		out = append(out, TraceStep{Label: c.label[i], State: c.states[i], Call: c.via[i]})
	}
	for l, r := 0, len(out)-1; l < r; l, r = l+1, r-1 {
		out[l], out[r] = out[r], out[l]
	}
	return out
}

func (c *Checker) result(kind Kind, name, msg string, trace []TraceStep) *Result {
	return &Result{Kind: kind, Name: name, Message: msg, Trace: trace}
}

// checkRules evaluates the invariants in a state; nil means they hold.
func (c *Checker) checkRules(i int32) *Result {
	s := c.states[i]
	for _, r := range c.m.Invariants {
		v, err := c.in.CallRule(r.Decl, s)
		if res := c.ruleError(err, r.Name, i, ""); res != nil {
			return res
		}
		if b, ok := v.(bool); ok && !b {
			return c.result(InvariantViolated, r.Name, fmt.Sprintf("Invariant %s is violated.", r.Name), c.trace(i))
		}
	}
	return nil
}

func (c *Checker) ruleError(err error, name string, i int32, step string) *Result {
	if err == nil {
		return nil
	}
	var unsupported *interp.Unsupported
	if errors.As(err, &unsupported) {
		return c.result(Unsupported, name, err.Error(), nil)
	}
	tr := c.trace(i)
	return c.result(RuntimeError, name, fmt.Sprintf("Evaluating %s failed: %v", name, err), tr)
}

func (c *Checker) seenBefore(s *interp.State) bool {
	_, ok := c.seen[c.fingerprint(s)]
	return ok
}

// traceTo is the trace to a state not kept: its parent's trace and a step.
func (c *Checker) traceTo(s *interp.State, parent int32, label string) []TraceStep {
	var tr []TraceStep
	if parent >= 0 {
		tr = c.trace(parent)
	}
	return append(tr, TraceStep{Label: label, State: s, Call: c.pendingCall})
}

// constraintsHoldIn evaluates the //tla:constraint functions in a state.
func (c *Checker) constraintsHoldIn(s *interp.State, parent int32, label string) (bool, *Result) {
	for _, r := range c.m.Constraints {
		v, err := c.in.CallRule(r.Decl, s)
		if err != nil {
			res := c.ruleError(err, r.Name, 0, "")
			if res.Kind != Unsupported {
				res.Trace = c.traceTo(s, parent, label)
			}
			return false, res
		}
		if b, ok := v.(bool); ok && !b {
			return false, nil
		}
	}
	return true, nil
}

// checkRulesIn checks the invariants in a state the constraint rejected.
func (c *Checker) checkRulesIn(s *interp.State, parent int32, label string) *Result {
	for _, r := range c.m.Invariants {
		v, err := c.in.CallRule(r.Decl, s)
		if err != nil {
			res := c.ruleError(err, r.Name, 0, "")
			if res.Kind != Unsupported {
				res.Trace = c.traceTo(s, parent, label)
			}
			return res
		}
		if b, ok := v.(bool); ok && !b {
			return c.result(InvariantViolated, r.Name, fmt.Sprintf("Invariant %s is violated.", r.Name), c.traceTo(s, parent, label))
		}
	}
	return nil
}

func (c *Checker) add(s *interp.State, parent int32, label string) (int32, bool) {
	fp := c.fingerprint(s)
	if i, ok := c.seen[fp]; ok {
		return i, false
	}
	i := int32(len(c.states))
	c.seen[fp] = i
	c.states = append(c.states, s)
	c.parent = append(c.parent, parent)
	c.label = append(c.label, label)
	c.via = append(c.via, c.pendingCall)
	d := int32(1)
	if parent >= 0 {
		d = c.depth[parent] + 1
	}
	c.depth = append(c.depth, d)
	c.edges = append(c.edges, nil)
	return i, true
}

// Run explores the state graph.
func (c *Checker) Run() *Result {
	start := time.Now()
	res := c.run()
	res.InitStates = c.initCount
	res.Elapsed = time.Since(start)
	res.Generated = c.generated
	res.Distinct = len(c.states)
	for _, d := range c.depth {
		if int(d) > res.Depth {
			res.Depth = int(d)
		}
	}
	return res
}

// NothingToCheck says why a check of m could not fail, or "" if it could: a
// model with no actions and no rules, such as one whose functions are not
// exported, must not pass.
func NothingToCheck(m *model.Model, opts Options) string {
	if len(m.Actions)+len(m.Invariants)+len(m.StepRules)+len(m.Properties) > 0 || opts.CheckDeadlock {
		return ""
	}
	return m.Name + ": nothing to check: no actions and no rules. An action is an exported function with no results, a rule an exported function that takes nothing and returns a bool; methods are not called on their own."
}

func (c *Checker) run() *Result {
	if why := NothingToCheck(c.m, c.opts); why != "" {
		return c.result(Unsupported, "", why, nil)
	}
	c.changes = make([]bool, len(c.m.Actions))
	inits, err := c.in.InitStates()
	if err != nil {
		var unsupported *interp.Unsupported
		if errors.As(err, &unsupported) {
			return c.result(Unsupported, "", err.Error(), nil)
		}
		return c.result(RuntimeError, "", "Computing the initial states failed: "+err.Error(), nil)
	}
	var combos [][][]interp.Value
	for _, a := range c.m.Actions {
		args, err := c.in.ArgCombos(a)
		if err != nil {
			return c.result(Unsupported, a.Name, err.Error(), nil)
		}
		combos = append(combos, args)
	}
	var queue []int32
	for _, s := range inits {
		c.generated++
		if ok, res := c.constraintsHoldIn(s, -1, "Initial predicate"); res != nil {
			return res
		} else if !ok {
			if res := c.checkRulesIn(s, -1, "Initial predicate"); res != nil {
				return res
			}
			continue
		}
		i, isNew := c.add(s, -1, "Initial predicate")
		if !isNew {
			continue
		}
		c.initCount = len(c.states)
		if res := c.checkRules(i); res != nil {
			return res
		}
		queue = append(queue, i)
	}
	c.initCount = len(c.states)
	for head := 0; head < len(queue); head++ {
		i := queue[head]
		s := c.states[i]
		sfp := c.fingerprint(s)
		enabled := 0
		curAction := 0
		try := func(step *interp.Step, err error) *Result {
			if errors.Is(err, interp.ErrNotEnabled) {
				return nil
			}
			if err != nil {
				return c.stepError(i, err, curAction)
			}
			if callsInFlight(step.Next) > c.opts.MaxTasks {
				return nil
			}
			if c.fingerprint(step.Next) == sfp {
				return nil // a call that changes nothing is not a step
			}
			if curAction >= 0 {
				c.changes[curAction] = true
			}
			c.pendingCall = step.Call
			defer func() { c.pendingCall = nil }()
			c.generated++
			enabled++
			for _, r := range c.m.StepRules {
				v, err := c.in.CallStepRule(r.Decl, step, s)
				if err != nil || v == false {
					tr := append(c.trace(i), TraceStep{Label: step.Label, State: step.Next, Call: step.Call})
					if err != nil {
						var unsupported *interp.Unsupported
						if errors.As(err, &unsupported) {
							return c.result(Unsupported, r.Name, err.Error(), nil)
						}
						return c.result(RuntimeError, r.Name, fmt.Sprintf("Evaluating %s failed: %v", r.Name, err), tr)
					}
					return c.result(StepRuleViolated, r.Name, fmt.Sprintf("Action property %s is violated.", r.Name), tr)
				}
			}
			if len(c.m.Constraints) > 0 && !c.seenBefore(step.Next) {
				// As in TLC, a state the constraint rejects is checked
				// against the rules but neither kept nor explored.
				ok, res := c.constraintsHoldIn(step.Next, i, step.Label)
				if res != nil {
					return res
				}
				if !ok {
					if res := c.checkRulesIn(step.Next, i, step.Label); res != nil {
						return res
					}
					return nil
				}
			}
			j, isNew := c.add(step.Next, i, step.Label)
			fair := step.Fair
			if step.Call.Tick && c.opts.FairClock {
				fair = model.WeakFair
			}
			c.edges[i] = append(c.edges[i], edge{to: j, fair: fair, key: step.Key, label: step.Label})
			if isNew {
				if res := c.checkRules(j); res != nil {
					return res
				}
				if len(c.states) > c.opts.MaxStates {
					return c.result(MaxStates, "", fmt.Sprintf("Stopped at %d distinct states (--max-states); the search is incomplete.", c.opts.MaxStates), nil)
				}
				queue = append(queue, j)
			}
			return nil
		}
		failed := func(res *Result, call *interp.Call) *Result {
			res.Queue = len(queue) - head - 1
			if (res.Kind == RuntimeError || res.Kind == Panicked) && len(res.Trace) > 0 && res.Trace[len(res.Trace)-1].State == s {
				res.FailedCall = call
				switch {
				case call.Resume:
					res.FailedLabel = c.in.ResumeLabel(s.Tasks[taskIndex(s, call.TaskID)])
				case call.Tick:
					res.FailedLabel = "time passes"
				default:
					res.FailedLabel = c.in.CallLabel(call.Action, call.Args)
				}
			}
			return res
		}
		for a := range c.m.Actions {
			curAction = a
			for _, args := range combos[a] {
				for _, b := range c.in.Starts(s, a, args) {
					if res := try(b.Step, b.Err); res != nil {
						return failed(res, &interp.Call{Action: a, Args: args, Choices: b.Choices})
					}
				}
			}
		}
		for t, task := range s.Tasks {
			curAction = task.Action
			for _, b := range c.in.Resumes(s, t) {
				if res := try(b.Step, b.Err); res != nil {
					return failed(res, &interp.Call{Action: task.Action, Args: task.Args, TaskID: task.ID, Resume: true, Choices: b.Choices})
				}
			}
		}
		curAction = -1
		for _, b := range c.in.Ticks(s) {
			if res := try(b.Step, b.Err); res != nil {
				return failed(res, &interp.Call{Tick: true, Choices: b.Choices})
			}
		}
		if enabled == 0 && c.opts.CheckDeadlock {
			res := c.result(Deadlock, "", "Deadlock reached.", c.trace(i))
			res.Queue = len(queue) - head - 1
			for _, t := range s.Tasks {
				if t.Op != nil && t.Op.Chosen < 0 {
					res.Notes = append(res.Notes, fmt.Sprintf("%s is %s at line %d.", c.in.TaskLabel(t), c.in.Blocked(t), t.Line))
				}
				if !t.Until.IsZero() {
					res.Notes = append(res.Notes, fmt.Sprintf("%s sleeps until %s, past the end of the clock (%d steps of %s): this deadlock may only be the clock's limit; raise --max-clock-steps or --clock-step.",
						c.in.TaskLabel(t), interp.FormatTime(t.Until), c.in.MaxClockSteps(), c.in.ClockStep()))
				}
			}
			return res
		}
	}
	res := c.checkProperties()
	if res == nil {
		res = c.result(Pass, "", "Model checking completed. No error has been found.", nil)
		for a, changed := range c.changes {
			if !changed {
				res.Notes = append(res.Notes, fmt.Sprintf("Warning: %s never changed the state; check that some call of it can.", c.m.Actions[a].Name))
			}
		}
	}
	return res
}

func (c *Checker) stepError(i int32, err error, action int) *Result {
	var unsupported *interp.Unsupported
	if errors.As(err, &unsupported) {
		return c.result(Unsupported, "", err.Error(), nil)
	}
	var refusal *interp.Refusal
	if errors.As(err, &refusal) {
		if refusal.Goroutine {
			return c.result(Panicked, "", "A goroutine panicked: "+err.Error(), c.trace(i))
		}
		if !c.opts.StrictPanics {
			return nil
		}
		expected, err2 := c.expected(refusal, action)
		if err2 != nil {
			return c.stepError(i, err2, action)
		}
		if expected {
			return nil
		}
		return c.result(Panicked, "", "A call panicked: "+err.Error(), c.trace(i))
	}
	return c.result(RuntimeError, "", "A call failed with a Go runtime error: "+err.Error(), c.trace(i))
}

// expected reports whether a panic carries an error the action, or
// --expect, declares: such a panic refuses the call even with
// --strict-panics.
func (c *Checker) expected(r *interp.Refusal, action int) (bool, error) {
	if r.Value == nil {
		return true, nil // tla.Assume
	}
	names := append([]string{}, c.opts.Expect...)
	if action >= 0 {
		names = append(names, c.m.Actions[action].Expected...)
	}
	for _, n := range names {
		if idx := c.m.VarNamed(n); idx >= 0 {
			if is, err := c.in.PanickedWith(r, idx); is || err != nil {
				return is, err
			}
		}
	}
	return false, nil
}

// ---- printing ----

// Print writes a result the way TLC and tla-py print theirs.
func Print(w io.Writer, m *model.Model, in *interp.Interp, res *Result) {
	if res.Kind == Pass {
		fmt.Fprintln(w, res.Message)
	} else {
		fmt.Fprintln(w, "Error: "+res.Message)
	}
	if len(res.Trace) > 0 {
		if res.Kind == PropertyViolated {
			fmt.Fprintln(w, "Error: The following behavior constitutes a counter-example:")
		} else if res.Kind == Pass {
			fmt.Fprintln(w, "The behavior is:")
		} else {
			fmt.Fprintln(w, "Error: The behavior up to this point is:")
		}
		for n, st := range res.Trace {
			fmt.Fprintf(w, "State %d: <%s>\n", n+1, st.Label)
			fmt.Fprint(w, FormatState(m, in, st.State))
			fmt.Fprintln(w)
		}
		switch {
		case res.FailedLabel != "":
			fmt.Fprintf(w, "Then <%s> fails.\n", res.FailedLabel)
		case res.Stutter:
			fmt.Fprintf(w, "State %d: Stuttering\n", len(res.Trace)+1)
		case res.LoopTo > 0:
			fmt.Fprintf(w, "Back to state %d: <%s>\n", res.LoopTo, res.LoopLabel)
		}
	}
	for _, n := range res.Notes {
		fmt.Fprintln(w, n)
	}
	if res.Kind != Unsupported {
		fmt.Fprintf(w, "%d states generated, %d distinct states found, %d states left on queue.\n", res.Generated, res.Distinct, res.Queue)
		fmt.Fprintf(w, "The depth of the complete state graph search is %d.\n", res.Depth)
		fmt.Fprintf(w, "Finished in %s.\n", res.Elapsed.Round(time.Millisecond))
	}
}

// FormatState prints the variables of a state and the calls in flight.
func FormatState(m *model.Model, in *interp.Interp, s *interp.State) string {
	var b strings.Builder
	for i, v := range m.Vars {
		fmt.Fprintf(&b, "  %s = %s\n", v.Name, interp.Format(s.Globals[i]))
	}
	if m.TimeUse != nil {
		fmt.Fprintf(&b, "  time = %s\n", interp.FormatTime(in.Now(s)))
	}
	for _, t := range s.Tasks {
		how := "paused"
		if t.Go && t.Fresh {
			how = "not started"
		}
		if t.Waiting != nil {
			how = "waiting for a mutex"
		}
		if t.Op != nil {
			how = in.Blocked(t)
		}
		if !t.Until.IsZero() {
			how = "in time.Sleep until " + interp.FormatTime(t.Until) + ","
		}
		fmt.Fprintf(&b, "  (%s %s at line %d)\n", in.TaskLabel(t), how, t.Line)
	}
	for a, n := range s.Calls {
		if max := m.Actions[a].MaxCalls; max > 0 && n > 0 {
			fmt.Fprintf(&b, "  (%s() started %d of %d times)\n", m.Actions[a].Name, n, max)
		}
	}
	return b.String()
}

// callsInFlight counts the action calls in flight, which --max-tasks
// bounds; goroutines are not counted, since a model starts only the ones
// its code starts.
func callsInFlight(s *interp.State) int {
	n := 0
	for _, t := range s.Tasks {
		if !t.Go {
			n++
		}
	}
	return n
}

func taskIndex(s *interp.State, id int) int {
	for i, t := range s.Tasks {
		if t.ID == id {
			return i
		}
	}
	return -1
}
