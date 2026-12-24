package main

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"compress/gzip"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"html/template"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

//go:embed playground/page.js
var playgroundJS []byte

//go:embed playground/main.go
var checkerGo []byte

//go:embed playground/worker.js
var workerJS []byte

//go:embed playground/page.css
var playgroundCSS []byte

type example struct {
	File   string `json:"file"`
	Title  string `json:"title"`
	Source string `json:"source"`
}

// The playground's examples: files of the repository.
var examples = []struct{ path, title string }{
	{"examples/lostupdate/lostupdate.go", "A lost update"},
	{"examples/mutex/mutex.go", "The same, with a mutex"},
	{"testdata/models/embed_copied_lock.go", "A lock that is copied"},
	{"examples/bank/bank.go", "A negative transfer"},
	{"examples/tickets/tickets.go", "Two buyers, one ticket"},
	{"testdata/models/chan_pool_bug.go", "A worker pool"},
	{"testdata/models/clock_lease.go", "A lease that expires"},
	{"examples/job/job.go", "A job that never finishes"},
	{"examples/flap/flap.go", "A server that flaps"},
}

// playgroundPackages are the packages the playground can type-check: what
// tla-go runs, and common others, so that a model that uses those is told
// what is not supported, as on the command line.
var playgroundPackages = []string{"bytes", "cmp", "context", "errors", "fmt", "io", "log", "maps", "math",
	"math/rand", "os", "reflect", "runtime", "slices", "sort", "strconv", "strings", "sync", "sync/atomic", "time", "unicode",
	"unicode/utf8"}

// buildPlayground writes the playground page and compiles the checker to
// WebAssembly for it.
func buildPlayground(root, out string) error {
	var list []example
	for _, e := range examples {
		src, err := os.ReadFile(filepath.Join(root, e.path))
		if err != nil {
			return err
		}
		list = append(list, example{File: filepath.Base(e.path), Title: e.title, Source: withoutVerdict(string(src))})
	}
	data, err := json.Marshal(list) // escapes <, so it can stand in a script element
	if err != nil {
		return err
	}
	for _, l := range languages {
		words, err := scriptWords(l.Lang)
		if err != nil {
			return err
		}
		page := l.frame("playground.html")
		page["Examples"], page["ExamplesJSON"], page["Words"] = list, template.JS(data), template.JS(words)
		if err := writePage(filepath.Join(out, l.Dir, "playground.html"), playTmpl, page); err != nil {
			return err
		}
	}
	wasm, err := buildWasm()
	if err != nil {
		return err
	}
	std, err := exportData()
	if err != nil {
		return err
	}
	glue, err := goOutput("env", "GOROOT")
	if err != nil {
		return err
	}
	goroot := strings.TrimSpace(string(glue))
	support, err := os.ReadFile(filepath.Join(goroot, "lib", "wasm", "wasm_exec.js"))
	if err != nil { // before Go 1.24
		if support, err = os.ReadFile(filepath.Join(goroot, "misc", "wasm", "wasm_exec.js")); err != nil {
			return err
		}
	}
	for name, data := range map[string][]byte{
		"playground.js":  playgroundJS,
		"playground.css": playgroundCSS,
		"worker.js":      workerJS,
		"wasm_exec.js":   support,
		"tla-go.wasm.gz": wasm,
		"std.zip":        std,
	} {
		if err := os.WriteFile(filepath.Join(out, name), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// scriptText is text the playground shows from its scripts: T("...") in
// page.js, end("...") in the checker's main.go.
var scriptText = regexp.MustCompile(`\b(?:T|end)\(("(?:[^"\\]|\\.)*")`)

// scriptWords is the scripts' text in a language, as JSON.
func scriptWords(lang string) ([]byte, error) {
	words := map[string]string{}
	for _, src := range [][]byte{playgroundJS, checkerGo} {
		for _, m := range scriptText.FindAllSubmatch(src, -1) {
			s, err := strconv.Unquote(string(m[1]))
			if err != nil {
				return nil, err
			}
			if words[s], err = tr(lang, s); err != nil {
				return nil, err
			}
		}
	}
	return json.Marshal(words)
}

// withoutVerdict drops the lines the test suite reads.
func withoutVerdict(src string) string {
	var keep []string
	for _, line := range strings.Split(src, "\n") {
		if !strings.HasPrefix(line, "// want:") && !strings.HasPrefix(line, "// tlc:") && !strings.HasPrefix(line, "// flags:") {
			keep = append(keep, line)
		}
	}
	return strings.Join(keep, "\n")
}

func goOutput(args ...string) ([]byte, error) {
	cmd := exec.Command("go", args...)
	if args[0] != "env" { // go run builds for this machine; the page needs the browser's
		cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return out, nil
}

func buildWasm() ([]byte, error) {
	dir, err := os.MkdirTemp("", "tla-go-site-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "tla-go.wasm")
	if _, err := goOutput("build", "-trimpath", "-ldflags=-s -w", "-o", file, "./playground"); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	z, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
	z.Write(data)
	if err := z.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// exportData zips the types of the standard library's packages, which the
// checker in the browser reads instead of their source.
func exportData() ([]byte, error) {
	list, err := goOutput(append([]string{"list", "-export", "-f", "{{.ImportPath}} {{.Export}}"}, playgroundPackages...)...)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, line := range strings.Split(strings.TrimSpace(string(list)), "\n") {
		name, file, _ := strings.Cut(line, " ")
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		// An archive: its first member holds the types, the next the code.
		const magic, header = 8, 60
		if len(data) < magic+header {
			return nil, fmt.Errorf("%s: no export data", name)
		}
		size, err := strconv.Atoi(strings.TrimSpace(string(data[magic+48 : magic+58])))
		if err != nil || !bytes.HasPrefix(data[magic:], []byte("__.PKGDEF")) || magic+header+size > len(data) {
			return nil, fmt.Errorf("%s: no export data", name)
		}
		w, err := z.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(data[:magic+header+size]); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// isModel reports whether a document's code is a whole Go file.
func isModel(code string) bool {
	f, err := parser.ParseFile(token.NewFileSet(), "", code, parser.SkipObjectResolution)
	return err == nil && len(f.Decls) > 1
}

// shareCode is a model as the playground's links carry it.
func shareCode(code string) string {
	var b bytes.Buffer
	w, _ := flate.NewWriter(&b, flate.BestCompression)
	w.Write([]byte(code))
	w.Close()
	return base64.RawURLEncoding.EncodeToString(b.Bytes())
}
