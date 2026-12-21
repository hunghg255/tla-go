// want: pass 3
// tlc: skip (errors are not translated to TLA+)
package m

import (
	"errors"
	"fmt"
)

var ErrEmpty = errors.New("empty")

var stack []int
var lastErr error

func pop() (int, error) {
	if len(stack) == 0 {
		return 0, fmt.Errorf("pop: %w", ErrEmpty)
	}
	x := stack[len(stack)-1]
	stack = stack[:len(stack)-1]
	return x, nil
}

func Push() {
	if len(stack) >= 2 {
		return
	}
	stack = append(stack, len(stack))
}

func Pop() {
	_, err := pop()
	if err != nil && !errors.Is(err, ErrEmpty) {
		lastErr = err
	}
}

func NoUnexpectedErrors() bool { return lastErr == nil }
