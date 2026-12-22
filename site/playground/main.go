//go:build js && wasm

// Command playground is tla-go for the browser: the website's playground
// page runs it in a worker. It is the checker the command line runs,
// without the replay, which needs the Go compiler.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/importer"
	"go/token"
	"go/types"
	"io"
	"strconv"
	"strings"
	"syscall/js"

	"github.com/hunghg255/tla-go/internal/check"
	"github.com/hunghg255/tla-go/internal/interp"
	"github.com/hunghg255/tla-go/internal/model"
	"github.com/hunghg255/tla-go/internal/tlagen"
)

// The page draws at most this many states.
const maxDrawn = 80

type request struct {
	Name, Source  string
	MaxStates     int
	MaxTasks      int
	CheckDeadlock bool
	Crashes       bool
}

type response struct {
	Error   string   `json:"error,omitempty"` // the model did not load
	Status  string   `json:"status"`          // passed, failed, stopped or unsupported
	Title   string   `json:"title"`
	Rule    string   `json:"rule"`
	Steps   []step   `json:"steps"`
	End     string   `json:"end"` // what happens after the last state; the page translates it and fills in {0}, {1}
	EndArgs []string `json:"endArgs"`
	Loop    int      `json:"loop"` // the state it goes back to, from 1; 0 if none
	Notes   []string `json:"notes"`

	Schedule  string `json:"schedule"`
	Generated int    `json:"generated"`
	Distinct  int    `json:"distinct"`
	Depth     int    `json:"depth"`
	Output    string `json:"output"`
	TLA       string `json:"tla"`
	TLAError  string `json:"tlaError"`
	Nodes     []node `json:"nodes"`
	Edges     []link `json:"edges"`
}

func (r *response) end(text string, args ...string) { r.End, r.EndArgs = text, args }

type step struct {
	Label string     `json:"label"`
	Vars  []variable `json:"vars"`
	Calls []string   `json:"calls"` // the calls in flight
	Line  int        `json:"line"`  // of the action that made the step
	Lines []int      `json:"lines"` // where the calls in flight wait
	Node  int        `json:"node"`  // the state's place in Nodes, or -1
}

type variable struct {
	Name    string `json:"name"`
	Value   string `json:"value"`
	Changed bool   `json:"changed"`
}

type node struct {
	Depth int    `json:"depth"`
	Text  string `json:"text"`
}

type link struct {
	From  int    `json:"from"`
	To    int    `json:"to"`
	Label string `json:"label"`
}

func main() {
	js.Global().Set("tlaGoInit", js.FuncOf(func(_ js.Value, args []js.Value) any {
		data := make([]byte, args[0].Length())
		js.CopyBytesToGo(data, args[0])
		if err := loadStd(data); err != nil {
			return err.Error()
		}
		return ""
	}))
	js.Global().Set("tlaGoCheck", js.FuncOf(func(_ js.Value, args []js.Value) any {
		var req request
		var res *response
		if err := json.Unmarshal([]byte(args[0].String()), &req); err != nil {
			res = &response{Error: err.Error()}
		} else {
			res = run(req)
		}
		out, _ := json.Marshal(res)
		return string(out)
	}))
	select {}
}

// loadStd takes the standard library's export data, one file per package.
func loadStd(data []byte) error {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	files := map[string]*zip.File{}
	for _, f := range z.File {
		files[f.Name] = f
	}
	lookup := func(path string) (io.ReadCloser, error) {
		f := files[path]
		if f == nil {
			return nil, fmt.Errorf("the playground does not have the package %s; tla-go on your computer does", path)
		}
		return f.Open()
	}
	model.StdImporter = func(fset *token.FileSet) types.Importer { return importer.ForCompiler(fset, "gc", lookup) }
	return nil
}

func run(req request) (res *response) {
	defer func() {
		if r := recover(); r != nil {
			res = &response{Error: fmt.Sprintf("tla-go crashed, which is a bug: %v", r)}
		}
	}()
	m, err := model.LoadSource(req.Name, req.Source)
	if err != nil {
		return &response{Error: err.Error()}
	}
	c := check.New(m, check.Options{MaxStates: req.MaxStates, MaxTasks: req.MaxTasks,
		CheckDeadlock: req.CheckDeadlock, StrictPanics: req.Crashes})
	found := c.Run()
	in := c.Interp()
	res = &response{Title: found.Message, Rule: found.Name, Notes: found.Notes,
		Generated: found.Generated, Distinct: found.Distinct, Depth: found.Depth}
	switch found.Kind {
	case check.Pass:
		res.Status = "passed"
	case check.MaxStates:
		res.Status = "stopped"
	case check.Unsupported:
		res.Status = "unsupported"
	default:
		res.Status = "failed"
	}
	var out bytes.Buffer
	check.Print(&out, m, in, found)
	res.Output = out.String()

	place := map[*interp.State]int{}
	if g := c.Graph(); len(g.States) <= maxDrawn {
		for i, s := range g.States {
			place[s] = i
			res.Nodes = append(res.Nodes, node{g.Depth[i], check.FormatState(m, in, s)})
		}
		for _, e := range g.Edges {
			res.Edges = append(res.Edges, link{e.From, e.To, e.Label})
		}
	}
	for i, st := range found.Trace {
		s := step{Label: st.Label, Node: -1}
		if n, ok := place[st.State]; ok {
			s.Node = n
		}
		if st.Call != nil && st.Call.Action >= 0 && !st.Call.Tick {
			s.Line = m.Fset.Position(m.Actions[st.Call.Action].Decl.Pos()).Line
		}
		for _, line := range strings.Split(strings.TrimRight(check.FormatState(m, in, st.State), "\n"), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "(") {
				s.Calls = append(s.Calls, strings.TrimSuffix(line[1:], ")"))
				continue
			}
			if name, value, ok := strings.Cut(line, " = "); ok {
				v := variable{Name: name, Value: value}
				if i > 0 {
					before := res.Steps[i-1].Vars
					v.Changed = before[len(s.Vars)].Value != value
				}
				s.Vars = append(s.Vars, v)
			}
		}
		for _, t := range st.State.Tasks {
			s.Lines = append(s.Lines, t.Line)
		}
		res.Steps = append(res.Steps, s)
	}
	switch {
	case found.FailedLabel != "":
		res.end("{0} fails.", found.FailedLabel)
	case found.Stutter:
		res.end("Nothing more happens, ever.")
	case found.LoopTo > 0:
		res.Loop = found.LoopTo
		res.end("{0} goes back to state {1}, and this repeats forever.", found.LoopLabel, strconv.Itoa(found.LoopTo))
	}
	switch found.Kind {
	case check.InvariantViolated, check.StepRuleViolated, check.RuntimeError, check.Panicked, check.Deadlock:
		res.Schedule = c.Schedule(found)
	}
	tla, err := tlagen.Generate(m, in, tlagen.Options{MaxTasks: req.MaxTasks})
	var unsupported *tlagen.Unsupported
	switch {
	case errors.As(err, &unsupported):
		res.TLAError = unsupported.Error()
	case err != nil:
		res.TLAError = err.Error()
	default:
		res.TLA = tla.Module
	}
	return res
}
