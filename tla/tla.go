// Package tla holds the few helpers a tla-go model may call.
//
// A model is a plain Go file. Its package-level variables are the state,
// its exported functions without results are the actions, and its exported
// functions that take nothing and return a bool are the rules (invariants).
// The helpers below only matter to the checker: in a normal build they do
// nothing, so the model still compiles and runs as ordinary Go.
package tla

// Yield marks a point where another in-flight call may run before this one
// continues. It is the Go counterpart of an `await` in tla-py: each stretch
// of an action between two Yield calls runs atomically.
//
// In a normal program Yield asks the scheduler installed with SetScheduler,
// if any, and otherwise does nothing.
func Yield() {
	if hook := scheduler; hook != nil {
		hook()
	}
}

// Assume refuses the current call when cond is false, as if the call had
// never happened. It reads as a guard: tla.Assume(balance >= amount).
//
// In a normal program a false condition panics with ErrAssume.
func Assume(cond bool) {
	if !cond {
		panic(ErrAssume)
	}
}

// Old returns the value its argument had in the state before the step.
// It may only be used inside a function marked //tla:always, a rule about
// each step. In a normal program it returns its argument unchanged.
func Old[T any](value T) T { return value }

// ErrAssume is what Assume panics with in a normal program.
var ErrAssume = assumeError{}

type assumeError struct{}

func (assumeError) Error() string { return "tla: assumption refused the call" }

var scheduler func()

// SetScheduler installs a function that Yield calls. tla-go's replay
// harness uses it to run a counterexample against the real compiled code.
func SetScheduler(hook func()) { scheduler = hook }
