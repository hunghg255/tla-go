// want: pass 8
// tlc: skip (recover is not translated to TLA+)
package m

import (
	"errors"
	"fmt"
)

// A function that turns a panic into an error, as many packages do.

var errFull = errors.New("full")

var (
	items   []int
	lastErr error
	cleaned bool
)

func push(x int) {
	if len(items) == 2 {
		panic(errFull)
	}
	items = append(items, x)
}

func try(x int) (n int, err error) {
	defer func() { cleaned = true }()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("push: %w", r.(error))
		}
	}()
	push(x)
	return len(items), nil
}

//tla:values x 1, 2
func Push(x int) {
	n, err := try(x)
	if (err == nil) != (n > 0) {
		panic("a result and an error")
	}
	if err != nil {
		items = nil
	}
	lastErr = err
}

func ErrorSaysWhy() bool {
	return lastErr == nil || errors.Is(lastErr, errFull) && lastErr.Error() == "push: full"
}
func Cleaned() bool { return cleaned || items == nil && lastErr == nil }
