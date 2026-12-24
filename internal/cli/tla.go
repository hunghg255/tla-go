package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/hunghg255/tla-go/internal/check"
	"github.com/hunghg255/tla-go/internal/interp"
	"github.com/hunghg255/tla-go/internal/model"
	"github.com/hunghg255/tla-go/internal/tlagen"
	"github.com/hunghg255/tla-go/internal/tlc"
)

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// checkWithTLA translates the model to TLA+ for --frame, --emit-tla and
// --engine tlc.
func checkWithTLA(o *options, m *model.Model, stdout, stderr io.Writer) int {
	in := interp.New(m, o.check.Interp)
	out, err := tlagen.Generate(m, in, tlagen.Options{MaxTasks: o.check.MaxTasks, CheckDeadlock: o.check.CheckDeadlock})
	if err != nil {
		if o.engine == "tlc" {
			fmt.Fprintln(stderr, "tla-go:", err)
			fmt.Fprintln(stderr, "tla-go: run without --engine tlc to check this model with the native engine.")
			return 3
		}
		fmt.Fprintln(stderr, "tla-go: warning:", err)
	} else {
		if o.frame {
			fmt.Fprint(stdout, out.Frame)
		}
		if o.emitTLA != "" {
			if err := writeModule(o.emitTLA, out); err != nil {
				fmt.Fprintln(stderr, "tla-go:", err)
				return 1
			}
		}
	}
	if o.engine != "tlc" || check.NothingToCheck(m, o.check) != "" {
		return checkNative(o, m, stdout)
	}
	if o.check.StrictPanics {
		fmt.Fprintln(stderr, "tla-go: --strict-panics is not supported with --engine tlc")
		return 1
	}

	dir, err := os.MkdirTemp("", "tla-go-")
	if err != nil {
		fmt.Fprintln(stderr, "tla-go:", err)
		return 5
	}
	defer os.RemoveAll(dir)
	if err := writeModule(dir, out); err != nil {
		fmt.Fprintln(stderr, "tla-go:", err)
		return 5
	}
	spec := filepath.Join(dir, tlagen.ModuleName+".tla")
	text, code, err := tlc.Run(spec, append([]string{"-config", tlagen.ModuleName + ".cfg"}, o.tlcArgs...))
	if err != nil {
		fmt.Fprintln(stderr, "tla-go: TLC could not run:", err)
		return 5
	}
	verdict := tlc.Parse(text, code)
	if o.noCross {
		fmt.Fprint(stdout, text)
		fmt.Fprintf(stdout, "TLC %s: %s, %d distinct states (not cross-checked against the native engine).\n", tlc.Version, describe(verdict), verdict.Distinct)
		return map[tlc.Kind]int{tlc.Pass: 0, tlc.Invariant: 12, tlc.Action: 12, tlc.Temporal: 13, tlc.Deadlock: 11, tlc.Failure: 12}[verdict.Kind]
	}

	c := check.New(m, o.check)
	res := c.Run()
	header(stdout, m, c.Interp(), res)
	if res.Kind == check.MaxStates || res.Kind == check.Unsupported {
		check.Print(stdout, m, c.Interp(), res)
		return res.Kind.ExitCode()
	}
	if why := disagreement(res, verdict); why != "" {
		fmt.Fprintln(stdout, "Error: TLC and the native engine disagree, which is a bug in tla-go:", why)
		fmt.Fprintf(stdout, "TLC: %s %s, %d distinct states (exit %d)\n", verdict.Kind, verdict.Name, verdict.Distinct, verdict.ExitCode)
		if verdict.FirstError != "" {
			fmt.Fprintln(stdout, "TLC said:", verdict.FirstError)
		}
		fmt.Fprintln(stdout, "Native engine:")
		check.Print(stdout, m, c.Interp(), res)
		return 4
	}
	check.Print(stdout, m, c.Interp(), res)
	fmt.Fprintf(stdout, "TLC %s agrees: %s, %d distinct states.\n", tlc.Version, describe(verdict), verdict.Distinct)
	return replayTrace(o, m, c, res, stdout)
}

func describe(v *tlc.Verdict) string {
	if v.Kind == tlc.Pass {
		return "no error"
	}
	if v.Name != "" {
		return string(v.Kind) + " " + v.Name + " is violated"
	}
	return string(v.Kind) + " violated"
}

// disagreement compares the two verdicts; "" means they agree.
func disagreement(res *check.Result, v *tlc.Verdict) string {
	want := map[check.Kind]tlc.Kind{
		check.Pass:              tlc.Pass,
		check.InvariantViolated: tlc.Invariant,
		check.StepRuleViolated:  tlc.Action,
		check.PropertyViolated:  tlc.Temporal,
		check.Deadlock:          tlc.Deadlock,
		check.RuntimeError:      tlc.Failure,
	}[res.Kind]
	if want != v.Kind {
		return fmt.Sprintf("the native engine found %q, TLC found %q", want, v.Kind)
	}
	switch res.Kind {
	case check.Pass:
		if res.Distinct != v.Distinct {
			return fmt.Sprintf("the native engine found %d distinct states, TLC %d", res.Distinct, v.Distinct)
		}
	case check.InvariantViolated, check.StepRuleViolated, check.Deadlock:
		if !strings.EqualFold(strings.TrimSuffix(v.Name, "_"), res.Name) && v.Name != "" {
			return fmt.Sprintf("different rules broke: %s and %s", res.Name, v.Name)
		}
		if len(res.Trace) != v.TraceLen {
			return fmt.Sprintf("the shortest traces differ in length: %d and %d", len(res.Trace), v.TraceLen)
		}
	}
	return ""
}

func writeModule(dir string, out *tlagen.Output) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, tlagen.ModuleName+".tla"), []byte(out.Module), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, tlagen.ModuleName+".cfg"), []byte(out.Config), 0o644)
}

// checkSpec checks a plain TLA+ spec with the .cfg next to it, as TLC would.
func checkSpec(o *options, spec string, stdout, stderr io.Writer) int {
	spec = strings.TrimSuffix(strings.TrimSuffix(spec, ".cfg"), ".tla") + ".tla"
	if _, err := os.Stat(spec); err != nil {
		fmt.Fprintln(stderr, "tla-go:", err)
		return 1
	}
	abs, _ := filepath.Abs(spec)
	text, code, err := tlc.Run(abs, o.tlcArgs)
	if err != nil {
		fmt.Fprintln(stderr, "tla-go: TLC could not run:", err)
		return 5
	}
	fmt.Fprint(stdout, text)
	return code
}
