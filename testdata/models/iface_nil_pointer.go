// want: invariant NilWhenOK
// tlc: skip (interfaces are not translated to TLA+)
package m

// The classic: a nil *Problem returned as an error is not a nil error.

type Problem struct{ Msg string }

func (p *Problem) Error() string { return p.Msg }

func validate(n int) *Problem {
	if n < 0 {
		return &Problem{"negative"}
	}
	return nil
}

func check(n int) error { return validate(n) }

var (
	n   int
	err error
)

//tla:values x -1, 1
func Set(x int) {
	n = x
	err = check(x)
}

func NilWhenOK() bool { return n < 0 || err == nil }
