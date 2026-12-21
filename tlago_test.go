package tlago_test

import (
	"strings"
	"testing"

	tlago "github.com/hunghg255/tla-go"
)

func TestCheck(t *testing.T) {
	res, err := tlago.Check([]string{"examples/bank/bank.go"}, tlago.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != tlago.InvariantViolated || res.Rule != "NoOverdraft" || res.ExitCode != 12 {
		t.Fatalf("got %s %s (exit %d)", res.Status, res.Rule, res.ExitCode)
	}
	last := res.Trace[len(res.Trace)-1]
	if last.Action != "Transfer" || !strings.Contains(last.State["balances"], "-") {
		t.Errorf("last step: %+v", last)
	}
	if res.Schedule != `Transfer("alice", "bob", -3)` {
		t.Errorf("schedule %q", res.Schedule)
	}
}

func TestRun(t *testing.T) {
	res, err := tlago.Run([]string{"examples/lostupdate/lostupdate.go"}, "Increment(); Increment(); resume 1; resume 2", tlago.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != tlago.InvariantViolated || len(res.Trace) != 5 || len(res.Trace[2].Tasks) != 2 {
		t.Errorf("got %s, %d steps: %+v", res.Status, len(res.Trace), res.Trace)
	}
}

func TestTLA(t *testing.T) {
	module, config, err := tlago.TLA([]string{"examples/counter/counter.go"}, tlago.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(module, "MODULE TlaGoModel") || !strings.Contains(config, "INVARIANT") {
		t.Errorf("module:\n%s\nconfig:\n%s", module, config)
	}
}
