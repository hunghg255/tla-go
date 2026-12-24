// Package tlc finds, downloads and runs TLC, the TLA+ model checker, and
// reads its verdict.
package tlc

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// The pinned TLC release, the same one tla-py pins. It comes from tla-py's
// copy: the TLA+ project rebuilds v1.8.0 in place, so the file it serves
// under that name stops matching the checksum.
const (
	Version = "v1.8.0"
	SHA256  = "b6cd3c359d6b9f5ee8af6699fb8e0e87606cbbff644954fbe79fd8f4b68da6f7"
	URL     = "https://github.com/theexperiencecompany/tla-py/releases/download/tla2tools-7c00e6c/tla2tools.jar"
)

// ErrNoJava means TLC cannot run.
var ErrNoJava = errors.New("java was not found; install Java 11 or later to use TLC")

// CacheDir is where the jar is kept: $TLA_GO_CACHE_DIR or ~/.cache/tla-go.
func CacheDir() string {
	if d := os.Getenv("TLA_GO_CACHE_DIR"); d != "" {
		return d
	}
	if d, err := os.UserCacheDir(); err == nil {
		return filepath.Join(d, "tla-go")
	}
	return filepath.Join(os.TempDir(), "tla-go")
}

// FindJar returns $TLA2TOOLS_JAR, or the cached pinned release,
// downloading and checksum-verifying it the first time.
func FindJar() (string, error) {
	if j := os.Getenv("TLA2TOOLS_JAR"); j != "" {
		if _, err := os.Stat(j); err != nil {
			return "", fmt.Errorf("TLA2TOOLS_JAR points at %s, which is not a file", j)
		}
		return j, nil
	}
	jar := filepath.Join(CacheDir(), "tla2tools-"+Version+".jar")
	if _, err := os.Stat(jar); err == nil {
		return jar, nil
	}
	if err := os.MkdirAll(filepath.Dir(jar), 0o755); err != nil {
		return "", err
	}
	resp, err := http.Get(URL)
	if err != nil {
		return "", fmt.Errorf("downloading TLC: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("downloading TLC: %s", resp.Status)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("downloading TLC: %w", err)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != SHA256 {
		return "", fmt.Errorf("downloading TLC: %s does not have the expected SHA-256; set TLA2TOOLS_JAR to a tla2tools.jar of your own", URL)
	}
	// A name of its own: another tla-go may be downloading the jar too.
	tmp, err := os.CreateTemp(filepath.Dir(jar), "tla2tools-*.part")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name()) // gone already once renamed
	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Chmod(0o644), tmp.Close()); err != nil {
		return "", err
	}
	return jar, os.Rename(tmp.Name(), jar)
}

// Run runs TLC on spec (a .tla file) with the given options and returns
// its output and exit code.
func Run(spec string, args []string) (string, int, error) {
	java, err := exec.LookPath("java")
	if err != nil {
		return "", 0, ErrNoJava
	}
	jar, err := FindJar()
	if err != nil {
		return "", 0, err
	}
	meta, err := os.MkdirTemp("", "tla-go-states-")
	if err != nil {
		return "", 0, err
	}
	defer os.RemoveAll(meta)
	full := []string{"-XX:+UseParallelGC", "-cp", jar, "tlc2.TLC", "-metadir", meta, "-noGenerateSpecTE"}
	full = append(full, args...)
	full = append(full, filepath.Base(spec))
	cmd := exec.Command(java, full...)
	cmd.Dir = filepath.Dir(spec)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err = cmd.Run()
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return out.String(), 0, err
		}
		code = exit.ExitCode()
	}
	return out.String(), code, nil
}

// Kind of a TLC verdict.
type Kind string

const (
	Pass      Kind = "pass"
	Invariant Kind = "invariant"
	Action    Kind = "action property"
	Temporal  Kind = "temporal property"
	Deadlock  Kind = "deadlock"
	Failure   Kind = "error" // an evaluation error, a failed Assert...
)

// Verdict is what TLC reported.
type Verdict struct {
	Kind       Kind
	Name       string
	Distinct   int
	Generated  int
	TraceLen   int
	ExitCode   int
	FirstError string
}

var (
	reInvariant = regexp.MustCompile(`Error: Invariant (\S+) is violated`)
	reAction    = regexp.MustCompile(`Error: Action property (\S+) is violated`)
	reDistinct  = regexp.MustCompile(`(\d+) states generated, (\d+) distinct states found`)
	reState     = regexp.MustCompile(`(?m)^State (\d+):`)
)

// Parse reads TLC's output.
func Parse(out string, code int) *Verdict {
	v := &Verdict{ExitCode: code}
	if m := reDistinct.FindAllStringSubmatch(out, -1); m != nil {
		last := m[len(m)-1]
		v.Generated, _ = strconv.Atoi(last[1])
		v.Distinct, _ = strconv.Atoi(last[2])
	}
	for _, m := range reState.FindAllStringSubmatch(out, -1) {
		if n, _ := strconv.Atoi(m[1]); n > v.TraceLen {
			v.TraceLen = n
		}
	}
	switch {
	case strings.Contains(out, "Model checking completed. No error has been found."):
		v.Kind = Pass
	case reInvariant.MatchString(out):
		v.Kind = Invariant
		v.Name = reInvariant.FindStringSubmatch(out)[1]
	case reAction.MatchString(out):
		v.Kind = Action
		v.Name = reAction.FindStringSubmatch(out)[1]
	case strings.Contains(out, "Temporal properties were violated") || strings.Contains(out, "Temporal property"):
		v.Kind = Temporal
	case strings.Contains(out, "Deadlock reached"):
		v.Kind = Deadlock
	default:
		v.Kind = Failure
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, "Error:") || strings.Contains(line, "Exception") || strings.Contains(line, "Assert") {
				v.FirstError = strings.TrimSpace(line)
				break
			}
		}
	}
	return v
}
