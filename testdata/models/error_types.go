// want: pass 5
// flags: --strict-panics
// tlc: skip (interfaces are not translated to TLA+)
package m

// Error types of the model: errors.As, errors.Is with an Is method, Unwrap.

import (
	"errors"
	"fmt"
)

type LimitError struct{ Limit int }

func (e *LimitError) Error() string { return fmt.Sprintf("over the limit of %d", e.Limit) }

type OpError struct {
	Op  string
	Err error
}

func (e OpError) Error() string { return e.Op + ": " + e.Err.Error() }
func (e OpError) Unwrap() error { return e.Err }

type Code int

func (c Code) Error() string        { return fmt.Sprint("code ", int(c)) }
func (c Code) Is(target error) bool { return target == ErrTemporary && c >= 500 }

var (
	ErrTemporary       = errors.New("temporary")
	ErrFull      error = &LimitError{Limit: 2}

	n   int
	err error
)

// Add panics with an error that wraps ErrFull, so a strict check allows it.
//
//tla:expected ErrFull
func Add() {
	if n == 2 {
		panic(OpError{"add", fmt.Errorf("n is %d: %w", n, ErrFull)})
	}
	n++
}

//tla:values code 404, 503
func Fail(code int) {
	if n == 2 {
		err = OpError{"fetch", Code(code)}
	}
}

func AsLimit() bool {
	var limit *LimitError
	wrapped := fmt.Errorf("add: %w", ErrFull)
	return errors.As(wrapped, &limit) && limit.Limit == 2 && wrapped.Error() == "add: over the limit of 2"
}

func Temporary() bool {
	var code Code
	if !errors.As(err, &code) {
		return err == nil
	}
	return errors.Is(err, ErrTemporary) == (code == 503) && err.Error() == "fetch: "+code.Error()
}
