// want: invariant Clean
// tlc: skip (string functions are not translated to TLA+)
package m

import "strings"

var name = "x"

type Input string

const (
	Plain  Input = "a"
	Spaced Input = " a "
)

func Rename(s Input) {
	if strings.HasPrefix(name, "a") {
		return
	}
	name = string(s) // bug: forgets strings.TrimSpace
}

func Clean() bool {
	return strings.TrimSpace(name) == name
}
