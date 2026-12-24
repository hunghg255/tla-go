// Package cli is the tla-go command line.
package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/hunghg255/tla-go/internal/check"
	"github.com/hunghg255/tla-go/internal/interp"
	"github.com/hunghg255/tla-go/internal/model"
	"github.com/hunghg255/tla-go/internal/replay"
	"time"
)

const usage = `tla-go: find the bugs your Go tests miss.

Usage:
  tla-go [options] model.go [more.go | dir ...]
  tla-go [TLC options] Spec.tla
  tla-go --explain model.go

A model is a plain Go file. Its package-level variables are the state, its
exported functions without results are the actions, and its exported
functions that take nothing and return a bool are the rules. tla-go calls
every action with every argument, in every order, and checks every rule in
every state. tla.Yield() marks where another call may run in between.

Options:
  --max-states N      stop after N distinct states (default 1000000; exit 2)
  --max-tasks N       action calls in flight at once, paused or blocked (default 2)
  --check-deadlock    fail on a state where no action changes anything
  --strict-panics     fail on panics the model raises itself, too
  --crashes           the same as --strict-panics: report any panic, even
                      with no rules
  --expect ErrX       with --strict-panics, a panic carrying the error
                      variable ErrX refuses the call (repeatable; see also
                      //tla:expected on an action)
  --int-range A..B    ints tried for int parameters (default -3..3)
  --strings a,b,...   strings tried for string parameters (default "",a,b)
  --max-len N         longest slice or map tried (default 2)
  --clock-step D      for a model that reads the clock (time.Now, Sleep): how
                      far one "time passes" step moves it (default 1s)
  --max-clock-steps N how often time may pass in one behavior (default 3;
                      0: time never passes)
  --fair-clock        time passing is weakly fair: for properties, a
                      behavior does not stop while time can still pass
  --engine E          native (default): run the Go model directly;
                      tlc: translate to TLA+ and check with TLC, then
                      cross-check the verdict against the native engine
  --no-replay         do not run a counterexample on the compiled Go code
  --replay SCHEDULE   run one printed schedule ("Replay it:" line) instead of
                      the search, then on the compiled Go code
  --no-cross-check    with --engine tlc, print TLC's verdict without running
                      the native engine
  --emit-tla DIR      write the TLA+ translation (TlaGoModel.tla/.cfg) to DIR
  --frame             print an outline of the model's TLA+ before the check
  --explain           print, as JSON, what is checked and why; no check
  -h, --help          show this help

Exit codes: 0 no rule broke, 1 bad command line, 2 stopped at --max-states,
3 the model uses Go tla-go cannot run or has nothing to check, 4 TLC and the native engine (or the
compiled code, on replay) disagree,
5 TLC could not run, 11 deadlock, 12 a rule broke or the code crashed,
13 a property about the future broke.
`

type options struct {
	check    check.Options
	engine   string
	emitTLA  string
	frame    bool
	explain  bool
	noReplay bool
	replay   string
	noCross  bool
	current  string // the model file being checked
	files    []string
	tlcArgs  []string
}

func parseArgs(args []string) (*options, error) {
	o := &options{engine: "native"}
	need := func(i int, name string) (string, error) {
		if i+1 >= len(args) {
			return "", fmt.Errorf("%s needs a value", name)
		}
		return args[i+1], nil
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, value, hasValue := strings.Cut(a, "=")
		get := func() (string, error) {
			if hasValue {
				return value, nil
			}
			v, err := need(i, name)
			i++
			return v, err
		}
		intOpt := func(dst *int) error {
			v, err := get()
			if err != nil {
				return err
			}
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return fmt.Errorf("%s needs a number, not %q", name, v)
			}
			*dst = n
			return nil
		}
		var err error
		switch name {
		case "-h", "--help", "-help":
			return nil, errHelp
		case "--max-states":
			err = intOpt(&o.check.MaxStates)
		case "--max-tasks":
			err = intOpt(&o.check.MaxTasks)
		case "--max-len":
			err = intOpt(&o.check.Interp.MaxLen)
		case "--fair-clock":
			o.check.FairClock = true
		case "--max-clock-steps":
			if err = intOpt(&o.check.Interp.MaxClockSteps); err == nil && o.check.Interp.MaxClockSteps == 0 {
				o.check.Interp.MaxClockSteps = -1 // never
			}
		case "--clock-step":
			var v string
			if v, err = get(); err == nil {
				d, perr := time.ParseDuration(v)
				if perr != nil || d <= 0 {
					err = fmt.Errorf("--clock-step needs a duration above zero, such as 1s or 500ms, not %q", v)
				}
				o.check.Interp.ClockStep = d
			}
		case "--check-deadlock":
			o.check.CheckDeadlock = true
		case "--no-replay":
			o.noReplay = true
		case "--replay":
			o.replay, err = get()
		case "--no-cross-check":
			o.noCross = true
		case "--crashes":
			o.check.StrictPanics = true
		case "--expect":
			var v string
			if v, err = get(); err == nil {
				o.check.Expect = append(o.check.Expect, v)
			}
		case "--strict-panics":
			o.check.StrictPanics = true
		case "--int-range":
			var v string
			if v, err = get(); err == nil {
				lo, hi, ok := strings.Cut(v, "..")
				a, e1 := strconv.ParseInt(lo, 10, 64)
				b, e2 := strconv.ParseInt(hi, 10, 64)
				if !ok || e1 != nil || e2 != nil || a > b {
					err = fmt.Errorf("--int-range needs A..B, such as -3..3")
				}
				o.check.Interp.IntMin, o.check.Interp.IntMax = a, b
			}
		case "--strings":
			var v string
			if v, err = get(); err == nil {
				o.check.Interp.Strings = strings.Split(v, ",")
			}
		case "--engine":
			if o.engine, err = get(); err == nil && o.engine != "native" && o.engine != "tlc" {
				err = fmt.Errorf("--engine is native or tlc, not %q", o.engine)
			}
		case "--emit-tla":
			o.emitTLA, err = get()
		case "--frame":
			o.frame = true
		case "--explain":
			o.explain = true
		default:
			if strings.HasPrefix(a, "-") {
				// TLC's own options, for a .tla spec
				o.tlcArgs = append(o.tlcArgs, a)
				if takesValue(a) && i+1 < len(args) {
					i++
					o.tlcArgs = append(o.tlcArgs, args[i])
				}
				continue
			}
			o.files = append(o.files, a)
		}
		if err != nil {
			return nil, err
		}
	}
	return o, nil
}

func takesValue(flag string) bool {
	switch flag {
	case "-workers", "-depth", "-seed", "-aril", "-maxSetSize", "-lncheck", "-fp", "-fpbits", "-fpmem",
		"-checkpoint", "-config", "-dfid", "-coverage", "-metadir", "-dump", "-dumpTrace", "-userFile",
		"-inv", "-invlevel", "-postCondition", "-teSpecOutDir", "-recover", "-messagesAsErrors", "-suppressMessages":
		return true
	}
	return false
}

var errHelp = errors.New("help")

// Main runs the command line and returns the exit code.
func Main(args []string, stdout, stderr io.Writer) int {
	o, err := parseArgs(args)
	if errors.Is(err, errHelp) {
		fmt.Fprint(stdout, usage)
		return 0
	}
	if err != nil {
		fmt.Fprintln(stderr, "tla-go:", err)
		return 1
	}
	if len(o.files) == 0 {
		fmt.Fprint(stderr, usage)
		return 1
	}
	var goFiles, specs []string
	for _, f := range o.files {
		matches, _ := filepath.Glob(f)
		if len(matches) == 0 {
			matches = []string{f}
		}
		sort.Strings(matches)
		for _, m := range matches {
			if strings.HasSuffix(m, ".go") || isDir(m) {
				goFiles = append(goFiles, m)
			} else {
				specs = append(specs, m)
			}
		}
	}
	if o.explain {
		return explain(goFiles, stdout, stderr)
	}
	code := 0
	several := len(goFiles)+len(specs) > 1
	for _, f := range goFiles {
		if several {
			fmt.Fprintf(stdout, "Checking %s\n", f)
		}
		if c := checkModel(o, []string{f}, stdout, stderr); code == 0 {
			code = c
		}
	}
	for _, s := range specs {
		if several {
			fmt.Fprintf(stdout, "Checking %s\n", s)
		}
		if c := checkSpec(o, s, stdout, stderr); code == 0 {
			code = c
		}
	}
	return code
}

// refusedTLC are TLC options a Go model cannot take, and why.
var refusedTLC = map[string]string{
	"-config":           "tla-go writes the configuration",
	"-continue":         "tla-go stops at the first broken rule to replay it",
	"-inv":              "write the rule as a Go function",
	"-invlevel":         "write the rule as a Go function",
	"-postCondition":    "write the rule as a Go function",
	"-dfid":             "the cross-check compares a breadth-first search",
	"-simulate":         "the cross-check compares a full search",
	"-generate":         "the cross-check compares a full search",
	"-difftrace":        "tla-go reads TLC's full states",
	"-view":             "tla-go reads TLC's full states",
	"-tool":             "tla-go reads TLC's output itself",
	"-metadir":          "tla-go sets it",
	"-recover":          "tla-go does not keep checkpoints",
	"-coverage":         "it works on the TLA+ itself",
	"-debugger":         "it works on the TLA+ itself",
	"-generateSpecTE":   "it works on the TLA+ itself",
	"-teSpecOutDir":     "it works on the TLA+ itself",
	"-loadTrace":        "it works on the TLA+ itself",
	"-messagesAsErrors": "it works on the TLA+ itself",
	"-suppressMessages": "it works on the TLA+ itself",
}

// tlcOptionsError says why a Go model cannot take o's TLC options.
func tlcOptionsError(o *options) error {
	if len(o.tlcArgs) == 0 {
		return nil
	}
	if o.engine != "tlc" {
		return fmt.Errorf("%s is a TLC option: it applies to a .tla spec or --engine tlc", o.tlcArgs[0])
	}
	for _, a := range o.tlcArgs {
		if why, ok := refusedTLC[a]; ok {
			return fmt.Errorf("%s does not apply to a Go model: %s (write the TLA+ with --emit-tla DIR and check DIR/TlaGoModel.tla instead)", a, why)
		}
	}
	return nil
}

func checkModel(o *options, files []string, stdout, stderr io.Writer) int {
	o.current = files[0]
	if err := tlcOptionsError(o); err != nil {
		fmt.Fprintln(stderr, "tla-go:", err)
		return 1
	}
	m, err := model.Load(files...)
	if err != nil {
		fmt.Fprintln(stderr, "tla-go:", err)
		return 1
	}
	for _, e := range o.check.Expect {
		if err := m.CheckExpected(e); err != nil {
			fmt.Fprintln(stderr, "tla-go: --expect:", err)
			return 1
		}
	}
	if o.replay != "" {
		if o.engine == "tlc" {
			fmt.Fprintln(stderr, "tla-go: --replay runs the native engine; leave out --engine tlc")
			return 1
		}
		return checkSchedule(o, m, stdout, stderr)
	}
	if o.frame || o.emitTLA != "" || o.engine == "tlc" {
		return checkWithTLA(o, m, stdout, stderr)
	}
	return checkNative(o, m, stdout)
}

func checkNative(o *options, m *model.Model, stdout io.Writer) int {
	c := check.New(m, o.check)
	res := c.Run()
	header(stdout, m, c.Interp(), res)
	check.Print(stdout, m, c.Interp(), res)
	return replayTrace(o, m, c, res, stdout)
}

// checkSchedule runs one schedule given with --replay.
func checkSchedule(o *options, m *model.Model, stdout, stderr io.Writer) int {
	c := check.New(m, o.check)
	res, err := c.RunSchedule(o.replay)
	if err != nil {
		fmt.Fprintln(stderr, "tla-go: --replay:", err)
		return 1
	}
	header(stdout, m, c.Interp(), res)
	check.Print(stdout, m, c.Interp(), res)
	return replayTrace(o, m, c, res, stdout)
}

// shellQuote quotes s for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// replayTrace runs a safety counterexample on the compiled Go code and
// reports whether the code reaches the same states.
func replayTrace(o *options, m *model.Model, c *check.Checker, res *check.Result, stdout io.Writer) int {
	code := res.Kind.ExitCode()
	switch res.Kind {
	case check.InvariantViolated, check.StepRuleViolated, check.RuntimeError, check.Panicked, check.Deadlock:
		if o.replay == "" {
			if sched := c.Schedule(res); sched != "" {
				fmt.Fprintf(stdout, "Replay it: tla-go %s --replay %s\n", o.current, shellQuote(sched))
			}
		}
	case check.Pass:
		if o.replay == "" {
			return code
		}
	default:
		return code
	}
	if o.noReplay || len(res.Trace) == 0 {
		return code
	}
	out := replay.Replay(m, c.Interp(), res)
	switch {
	case out.Skipped:
		fmt.Fprintln(stdout, "Not replayed on the compiled Go code:", out.Reason+".")
	case out.Agrees:
		fmt.Fprintln(stdout, "Replayed on the compiled Go code: it reaches the same states.")
	default:
		fmt.Fprintln(stdout, "Error: the compiled Go code does not follow this trace, which is a bug in tla-go:", out.Reason+".")
		return 4
	}
	return code
}

func header(w io.Writer, m *model.Model, in *interp.Interp, res *check.Result) {
	rules := len(m.Invariants) + len(m.StepRules)
	fmt.Fprintf(w, "Checking %s: %d state variables, %d actions, %d invariants and checks, %d properties, %d initial states.\n",
		m.Name, len(m.Vars), len(m.Actions), rules, len(m.Properties), res.InitStates)
	if m.TimeUse != nil {
		fmt.Fprintln(w, clockLine(in))
	}
}

// clockLine says how the logical clock moves.
func clockLine(in *interp.Interp) string {
	if in.MaxClockSteps() == 0 {
		return "The clock starts at " + interp.Epoch.Format(time.RFC3339) + " (start) and time never passes (--max-clock-steps 0)."
	}
	return fmt.Sprintf("The clock starts at %s (start); time passes in steps of %s, at most %d times (--clock-step, --max-clock-steps).",
		interp.Epoch.Format(time.RFC3339), in.ClockStep(), in.MaxClockSteps())
}

func explain(files []string, stdout, stderr io.Writer) int {
	type fn struct {
		Name   string `json:"name"`
		Role   string `json:"role"`
		Detail string `json:"detail,omitempty"`
	}
	type report struct {
		File      string   `json:"file"`
		State     []string `json:"state"`
		Functions []fn     `json:"functions"`
		Clock     string   `json:"clock,omitempty"`
		Error     string   `json:"error,omitempty"`
	}
	var out []report
	code := 0
	for _, f := range files {
		m, err := model.Load(f)
		if err != nil {
			out = append(out, report{File: f, Error: err.Error()})
			code = 1
			continue
		}
		r := report{File: f}
		for _, v := range m.Vars {
			desc := v.Name + " " + v.Obj.Type().String()
			if v.IsAny {
				desc += " (every value)"
			}
			r.State = append(r.State, desc)
		}
		in := interp.New(m, interp.Options{})
		if m.TimeUse != nil {
			r.Clock = clockLine(in)
		}
		for _, a := range m.Actions {
			detail := ""
			combos, err := in.ArgCombos(a)
			if err != nil {
				detail = err.Error()
			} else {
				detail = fmt.Sprintf("%d argument lists", len(combos))
			}
			switch a.Fairness {
			case model.WeakFair:
				detail += ", fair"
			case model.StrongFair:
				detail += ", strongly fair"
			}
			if a.MaxCalls > 0 {
				detail += fmt.Sprintf(", at most %d calls", a.MaxCalls)
			}
			if len(a.Expected) > 0 {
				detail += ", may panic with " + strings.Join(a.Expected, ", ")
			}
			r.Functions = append(r.Functions, fn{a.Name, "action", detail})
		}
		for _, x := range m.Invariants {
			r.Functions = append(r.Functions, fn{x.Name, "invariant", ""})
		}
		for _, x := range m.StepRules {
			r.Functions = append(r.Functions, fn{x.Name, "always", "a rule about each step"})
		}
		for _, x := range m.Constraints {
			r.Functions = append(r.Functions, fn{x.Name, "constraint", ""})
		}
		for _, p := range m.Properties {
			d := ""
			if p.Other != nil {
				d = "leads to " + p.Other.Name.Name
			}
			r.Functions = append(r.Functions, fn{p.Name, string(p.Kind), d})
		}
		for _, s := range m.Skipped {
			r.Functions = append(r.Functions, fn{s.Name, "not checked", s.Reason})
		}
		out = append(out, r)
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	enc.Encode(out)
	return code
}

func isDir(p string) bool {
	return !strings.HasSuffix(p, ".tla") && !strings.HasSuffix(p, ".cfg") && filepath.Ext(p) == "" && dirExists(p)
}
