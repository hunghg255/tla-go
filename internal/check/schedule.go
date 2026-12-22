package check

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"strconv"
	"strings"
	"time"

	"github.com/hunghg255/tla-go/internal/interp"
)

// A schedule is a trace written as text, so it can be run again:
//
//	init 0; Transfer("alice", "bob", -3); resume 1
//
// "init K" picks the K-th initial state (0 when left out), a call starts
// an action with those arguments, "resume N" resumes [task N], and "tick"
// lets time pass one clock step.

// Schedule writes res's trace, and the call that failed, as a schedule.
func (c *Checker) Schedule(res *Result) string {
	if len(res.Trace) == 0 {
		return ""
	}
	var parts []string
	if inits, err := c.in.InitStates(); err == nil && len(inits) > 1 {
		first := c.in.Encode(res.Trace[0].State)
		for k, s := range inits {
			if bytes.Equal(c.in.Encode(s), first) {
				parts = append(parts, "init "+strconv.Itoa(k))
				break
			}
		}
	}
	write := func(call *interp.Call) {
		var p string
		switch {
		case call.Tick:
			p = "tick"
		case call.Resume:
			p = "resume " + strconv.Itoa(call.TaskID)
		default:
			p = c.in.CallLabel(call.Action, call.Args)
		}
		if len(call.Choices) > 0 {
			p += " choosing"
			for _, k := range call.Choices {
				p += " " + strconv.Itoa(k)
			}
		}
		parts = append(parts, p)
	}
	for _, st := range res.Trace[1:] {
		if st.Call == nil {
			return ""
		}
		write(st.Call)
	}
	if res.FailedCall != nil {
		write(res.FailedCall)
	}
	return strings.Join(parts, "; ")
}

// RunSchedule runs one schedule instead of the whole search, checking the
// rules after every step. The error is for a schedule that does not fit
// the model: an unknown call, or a step that is not possible.
func (c *Checker) RunSchedule(text string) (*Result, error) {
	start := time.Now()
	res, err := c.runSchedule(text)
	if res != nil {
		res.Notes = c.notes
		res.Elapsed = time.Since(start)
		res.Generated = len(c.states)
		res.Distinct = len(c.states)
		res.Depth = len(c.states)
		res.InitStates = 1
	}
	return res, err
}

func (c *Checker) runSchedule(text string) (*Result, error) {
	steps := splitSchedule(text)
	inits, err := c.in.InitStates()
	if err != nil {
		return nil, err
	}
	pick := 0
	if len(steps) > 0 && strings.HasPrefix(steps[0], "init ") {
		pick, err = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(steps[0], "init ")))
		if err != nil || pick < 0 || pick >= len(inits) {
			return nil, fmt.Errorf("%q: there are %d initial states, numbered from 0", steps[0], len(inits))
		}
		steps = steps[1:]
	}
	// A step the code no longer takes (after a fix, say) is skipped and
	// noted, and the schedule goes on.
	skip := func(n int, text, why string) {
		c.notes = append(c.notes, fmt.Sprintf("Step %d of the schedule (%s) is skipped: %s.", n+1, text, why))
	}
	i := c.push(inits[pick], -1, "Initial predicate")
	if res := c.checkRules(i); res != nil {
		return res, nil
	}
	for n, text := range steps {
		s := c.states[i]
		var step *interp.Step
		var err error
		var call *interp.Call
		var label string
		var choices []int
		if k := strings.LastIndex(text, " choosing"); k >= 0 && !strings.Contains(text[k:], ")") {
			for _, f := range strings.Fields(text[k+len(" choosing"):]) {
				v, convErr := strconv.Atoi(f)
				if convErr != nil || v < 0 {
					return nil, fmt.Errorf("step %d (%s): write \"choosing\" and numbers from 0", n+1, text)
				}
				choices = append(choices, v)
			}
			text = strings.TrimSpace(text[:k])
		}
		if text == "tick" {
			call = &interp.Call{Tick: true}
			label = "time passes"
			step, err = c.in.TickWith(s, choices)
			if err == nil {
				label = step.Label
			}
		} else if rest, ok := strings.CutPrefix(text, "resume "); ok {
			id, convErr := strconv.Atoi(strings.TrimSpace(rest))
			for t, task := range s.Tasks {
				if convErr == nil && task.ID == id {
					call = &interp.Call{Action: task.Action, Args: task.Args, TaskID: id, Resume: true}
					label = c.in.ResumeLabel(task)
					step, err = c.in.ResumeWith(s, t, choices)
				}
			}
			if call == nil {
				skip(n, text, "there is no task "+strings.TrimSpace(rest)+" in flight")
				continue
			}
		} else {
			action, args, findErr := c.findCall(text)
			if findErr != nil {
				return nil, fmt.Errorf("step %d: %v", n+1, findErr)
			}
			call = &interp.Call{Action: action, Args: args}
			label = c.in.CallLabel(action, args)
			step, err = c.in.StartWith(s, action, args, choices)
		}
		call.Choices = choices
		var needed *interp.ChoiceNeeded
		if errors.As(err, &needed) {
			return nil, fmt.Errorf("step %d (%s): %v", n+1, text, err)
		}
		if errors.Is(err, interp.ErrNotEnabled) {
			skip(n, text, "it is not possible here")
			continue
		}
		if err != nil {
			res := c.stepError(i, err, call.Action)
			if res == nil {
				skip(n, text, "it is refused: "+err.Error())
				continue
			}
			if res.Kind == RuntimeError || res.Kind == Panicked {
				res.FailedCall, res.FailedLabel = call, label
			}
			return res, nil
		}
		if c.fingerprint(step.Next) == c.fingerprint(s) {
			skip(n, text, "it changes nothing")
			continue
		}
		if callsInFlight(step.Next) > c.opts.MaxTasks {
			return nil, fmt.Errorf("step %d (%s) puts more than %d calls in flight (--max-tasks)", n+1, text, c.opts.MaxTasks)
		}
		c.pendingCall = step.Call
		j := c.push(step.Next, i, step.Label)
		c.pendingCall = nil
		for _, r := range c.m.StepRules {
			v, err := c.in.CallRule(r.Decl, step.Next, s)
			if err != nil {
				return c.ruleError(err, r.Name, j, ""), nil
			}
			if v == false {
				return c.result(StepRuleViolated, r.Name, fmt.Sprintf("Action property %s is violated.", r.Name), c.trace(j)), nil
			}
		}
		if res := c.checkRules(j); res != nil {
			return res, nil
		}
		i = j
	}
	return c.result(Pass, "", "The schedule ran to its end. No error has been found.", c.trace(i)), nil
}

// push adds a state on the schedule's path, even one seen before.
func (c *Checker) push(s *interp.State, parent int32, label string) int32 {
	i := int32(len(c.states))
	c.seen[c.fingerprint(s)] = i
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
	return i
}

// findCall finds the action and arguments a call such as
// Transfer("alice", "bob", -3) names, among the ones the check tries.
func (c *Checker) findCall(text string) (int, []interp.Value, error) {
	want := normalizeCall(text)
	for a, act := range c.m.Actions {
		if !strings.HasPrefix(want, act.Name+"(") {
			continue
		}
		combos, err := c.in.ArgCombos(act)
		if err != nil {
			return 0, nil, err
		}
		for _, args := range combos {
			if normalizeCall(c.in.CallLabel(a, args)) == want {
				return a, args, nil
			}
		}
		// Not a call the check tries: read its arguments as Go constants.
		call, ok := parseCall(text)
		if !ok {
			return 0, nil, fmt.Errorf("%q is not a call", text)
		}
		args, err := c.in.ConstArgs(act, call)
		if err != nil {
			return 0, nil, fmt.Errorf("%s: %v", text, err)
		}
		return a, args, nil
	}
	if !strings.Contains(text, "(") {
		return 0, nil, fmt.Errorf("%q: write a call such as %s(), or resume N", text, text)
	}
	return 0, nil, fmt.Errorf("%s: the model has no such action", text)
}

// parseCall returns the source of a call's arguments.
func parseCall(text string) ([]string, bool) {
	e, err := parser.ParseExpr(text)
	if err != nil {
		return nil, false
	}
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return nil, false
	}
	var out []string
	for _, a := range call.Args {
		out = append(out, text[a.Pos()-1:a.End()-1])
	}
	return out, true
}

// normalizeCall drops the spaces outside string literals.
func normalizeCall(s string) string {
	var b strings.Builder
	quoted, escaped := false, false
	for _, r := range s {
		switch {
		case escaped:
			escaped = false
		case quoted && r == '\\':
			escaped = true
		case r == '"':
			quoted = !quoted
		case !quoted && (r == ' ' || r == '\t' || r == '\n'):
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// splitSchedule splits at the semicolons outside string literals.
func splitSchedule(s string) []string {
	var out []string
	quoted, escaped, start := false, false, 0
	for i, r := range s {
		switch {
		case escaped:
			escaped = false
		case quoted && r == '\\':
			escaped = true
		case r == '"':
			quoted = !quoted
		case !quoted && r == ';':
			if part := strings.TrimSpace(s[start:i]); part != "" {
				out = append(out, part)
			}
			start = i + 1
		}
	}
	if part := strings.TrimSpace(s[start:]); part != "" {
		out = append(out, part)
	}
	return out
}
