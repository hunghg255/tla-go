package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hunghg255/tla-go/internal/tlc"
)

// Each model in testdata/models states what checking it must find:
//
//	// want: pass N | invariant Name | action Name | temporal | deadlock |
//	//       runtime | panic | unsupported
//	// flags: extra command-line options
//	// tlc: skip        (the model uses Go the TLA+ translation does not cover)
type expectation struct {
	kind  string
	arg   string
	flags []string
	tlc   bool
}

func readExpectation(t *testing.T, path string) expectation {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e := expectation{tlc: true}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "// ") {
			break
		}
		key, value, _ := strings.Cut(strings.TrimPrefix(line, "// "), ":")
		value = strings.TrimSpace(value)
		switch key {
		case "want":
			e.kind, e.arg, _ = strings.Cut(value, " ")
		case "flags":
			e.flags = strings.Fields(value)
		case "tlc":
			e.tlc = !strings.HasPrefix(value, "skip")
		}
	}
	if e.kind == "" {
		t.Fatalf("%s has no // want: line", path)
	}
	return e
}

var exitCodes = map[string]int{
	"pass": 0, "invariant": 12, "action": 12, "runtime": 12, "panic": 12,
	"temporal": 13, "deadlock": 11, "unsupported": 3,
}

func models(t *testing.T) []string {
	var files []string
	for _, dir := range []string{"../../testdata/models", "../../examples/*"} {
		m, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		files = append(files, m...)
	}
	if len(files) == 0 {
		t.Fatal("no models found")
	}
	return files
}

func run(args ...string) (string, int) {
	var out, errOut bytes.Buffer
	code := Main(args, &out, &errOut)
	return out.String() + errOut.String(), code
}

func TestNativeEngine(t *testing.T) {
	for _, path := range models(t) {
		path := path
		if strings.Contains(path, "examples") {
			continue
		}
		t.Run(filepath.Base(path), func(t *testing.T) {
			e := readExpectation(t, path)
			out, code := run(append(e.flags, path)...)
			if want := exitCodes[e.kind]; code != want {
				t.Fatalf("exit %d, want %d (%s)\n%s", code, want, e.kind, out)
			}
			switch e.kind {
			case "pass":
				if want := e.arg + " distinct states found"; !strings.Contains(out, want) {
					t.Errorf("want %q in\n%s", want, out)
				}
			case "invariant":
				if want := "Invariant " + e.arg + " is violated"; !strings.Contains(out, want) {
					t.Errorf("want %q in\n%s", want, out)
				}
			case "action":
				if want := "Action property " + e.arg + " is violated"; !strings.Contains(out, want) {
					t.Errorf("want %q in\n%s", want, out)
				}
			}
		})
	}
}

// TestTLCAgrees translates every model to TLA+, checks it with TLC and
// requires the same verdict as the native engine. It needs Java and a TLC
// jar: set TLA2TOOLS_JAR, or TLA_GO_TLC_TESTS=1 to download the pinned one.
func TestTLCAgrees(t *testing.T) {
	if os.Getenv("TLA2TOOLS_JAR") == "" && os.Getenv("TLA_GO_TLC_TESTS") == "" {
		if _, err := os.Stat(filepath.Join(tlc.CacheDir(), "tla2tools-"+tlc.Version+".jar")); err != nil {
			t.Skip("no TLC jar: set TLA2TOOLS_JAR or TLA_GO_TLC_TESTS=1")
		}
	}
	for _, path := range models(t) {
		path := path
		e := expectation{kind: "pass", tlc: true}
		if !strings.Contains(path, "examples") {
			e = readExpectation(t, path)
		}
		if !e.tlc || e.kind == "unsupported" || e.kind == "panic" {
			continue
		}
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()
			out, code := run(append(append([]string{"--engine", "tlc"}, e.flags...), path)...)
			if code == 4 || code == 5 || code == 3 || !strings.Contains(out, "agrees") {
				t.Fatalf("exit %d\n%s", code, out)
			}
			if !strings.Contains(path, "examples") {
				if want := exitCodes[e.kind]; code != want {
					t.Fatalf("exit %d, want %d\n%s", code, want, out)
				}
			}
		})
	}
}

func TestExplain(t *testing.T) {
	out, code := run("--explain", "../../examples/bank/bank.go")
	if code != 0 || !strings.Contains(out, `"role": "action"`) || !strings.Contains(out, "28 argument lists") {
		t.Fatalf("exit %d\n%s", code, out)
	}
}

func TestBadOptions(t *testing.T) {
	bank := filepath.Join("..", "..", "examples", "bank", "bank.go")
	for _, args := range [][]string{{}, {"--max-states"}, {"--engine", "jvm", "x.go"}, {"--int-range", "3..1", "x.go"},
		{"-workers", "2", bank}, {"--engine", "tlc", "-continue", bank}, {"--expect", "ErrNope", bank},
		{"--replay", "Deposit(1)", bank}, {"--clock-step", "0s", bank}, {"--clock-step", "soon", bank},
		{"--max-clock-steps", "-1", bank}} {
		if _, code := run(args...); code != 1 {
			t.Errorf("%v: exit %d, want 1", args, code)
		}
	}
	if _, code := run("--help"); code != 0 {
		t.Errorf("--help: exit %d", code)
	}
}

// The clock line says how time moves, and a schedule can let time pass.
func TestClock(t *testing.T) {
	lease := filepath.Join("..", "..", "testdata", "models", "clock_lease.go")
	out, code := run("--clock-step", "500ms", "--max-clock-steps", "6", "--replay", "Acquire(\"a\"); Work(\"a\"); tick; tick; tick; resume 1; tick", lease)
	if code != 12 {
		t.Fatalf("exit %d, want 12\n%s", code, out)
	}
	for _, want := range []string{"time passes in steps of 500ms, at most 6 times", "<time passes to start+2s>", "time = start+1.5s", "Replayed on the compiled Go code"} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q in\n%s", want, out)
		}
	}
	out, _ = run("--check-deadlock", filepath.Join("..", "..", "testdata", "models", "clock_sleep.go"))
	if !strings.Contains(out, "past the end of the clock") {
		t.Errorf("want the note on the clock's limit in\n%s", out)
	}
}

func TestIntRange(t *testing.T) {
	out, code := run("--int-range", "0..1", "../../examples/bank/bank.go")
	if code != 0 {
		t.Fatalf("with amounts 0..1 the bank cannot overdraw; exit %d\n%s", code, out)
	}
	if !strings.Contains(out, "5 distinct states") {
		t.Errorf("want 5 distinct states:\n%s", out)
	}
}

func TestReplaySchedule(t *testing.T) {
	path := filepath.Join("..", "..", "examples", "lostupdate", "lostupdate.go")
	out, code := run("--no-replay", path)
	if code != 12 || !strings.Contains(out, "--replay 'Increment(); Increment(); resume 1; resume 2'") {
		t.Fatalf("exit %d, want 12 and a Replay it line:\n%s", code, out)
	}
	out, code = run("--no-replay", "--replay", "Increment(); Increment(); resume 1; resume 2", path)
	if code != 12 || !strings.Contains(out, "State 5: <Increment() resumes [task 2]>") {
		t.Errorf("the schedule: exit %d, want 12:\n%s", code, out)
	}
	out, code = run("--no-replay", "--replay", "Increment(); resume 1; resume 2", path)
	if code != 0 || !strings.Contains(out, "Step 3 of the schedule (resume 2) is skipped") {
		t.Errorf("a schedule that no longer fits: exit %d, want 0 and a skipped step:\n%s", code, out)
	}
	bank := filepath.Join("..", "..", "examples", "bank", "bank.go")
	out, code = run("--no-replay", "--replay", `Transfer("alice", "bob", -9)`, bank)
	if code != 12 || !strings.Contains(out, `"bob": -7`) {
		t.Errorf("a call outside the domain: exit %d, want 12:\n%s", code, out)
	}
}

// A model with nothing to run and nothing to break must not pass, with
// either engine; an action that never did anything is named.
func TestNothingChecked(t *testing.T) {
	empty := filepath.Join("..", "..", "testdata", "models", "nothing_to_check.go")
	for _, args := range [][]string{{empty}, {"--engine", "tlc", "--no-cross-check", empty}} {
		if out, code := run(args...); code != 3 || !strings.Contains(out, "nothing_to_check.go: nothing to check") {
			t.Errorf("%v: exit %d, want 3\n%s", args, code, out)
		}
	}
	if out, code := run("--check-deadlock", empty); code != 11 {
		t.Errorf("--check-deadlock: exit %d, want 11\n%s", code, out)
	}
	out, code := run(filepath.Join("..", "..", "testdata", "models", "never_changes.go"))
	if code != 0 || !strings.Contains(out, "Warning: Close never changed the state") || strings.Contains(out, "Warning: Open") {
		t.Errorf("exit %d, want 0 and a warning about Close only\n%s", code, out)
	}
}
