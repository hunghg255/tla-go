package replay

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/hunghg255/tla-go/internal/check"
	"github.com/hunghg255/tla-go/internal/model"
)

func run(t *testing.T, path string) (*model.Model, *check.Checker, *check.Result) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	m, err := model.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	c := check.New(m, check.Options{})
	res := c.Run()
	if len(res.Trace) < 2 {
		t.Fatalf("%s: want a counterexample, got %v", path, res.Kind)
	}
	return m, c, res
}

func TestReplayAgrees(t *testing.T) {
	for _, p := range []string{"../../examples/lostupdate/lostupdate.go", "../../testdata/models/runtime_error.go"} {
		m, c, res := run(t, p)
		if out := Replay(m, c.Interp(), res); !out.Agrees {
			t.Errorf("%s: %+v", p, out)
		}
	}
}

// A trace the code does not follow must be caught.
func TestReplayDisagrees(t *testing.T) {
	m, c, res := run(t, "../../examples/lostupdate/lostupdate.go")
	last := res.Trace[len(res.Trace)-1].State
	last.Globals[0] = int64(42)
	out := Replay(m, c.Interp(), res)
	if out.Agrees || out.Skipped || !strings.Contains(out.Reason, "42") {
		t.Errorf("want a disagreement about 42, got %+v", out)
	}
}
