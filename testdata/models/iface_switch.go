// want: pass 12
// tlc: skip (interfaces are not translated to TLA+)
package m

// A type switch over commands, which pauses inside a clause.

import "github.com/hunghg255/tla-go/tla"

type Command interface{ Name() string }

type Deposit struct{ N int }
type Withdraw struct{ N int }
type Reset struct{}

func (Deposit) Name() string  { return "deposit" }
func (Withdraw) Name() string { return "withdraw" }
func (*Reset) Name() string   { return "reset" }

var (
	balance int
	last    Command
)

func run(c Command) string {
	switch c := c.(type) {
	case nil:
		return "nothing"
	case Deposit:
		balance += c.N
	case Withdraw, *Reset: // c is a Command here
		if _, ok := c.(*Reset); ok || balance < 2 {
			balance = 0
			break
		}
		balance -= 2
	}
	return c.Name()
}

//tla:max_calls 1
func Pay() {
	switch c := Command(Deposit{2}).(type) {
	case Deposit:
		tla.Yield()
		balance += c.N
		last = c
	}
}

func Do() {
	if balance > 1 {
		return
	}
	for _, c := range []Command{nil, Deposit{3}, Withdraw{2}, last} {
		run(c)
	}
}

func Clear() {
	last = &Reset{}
	run(last)
}

func NotNegative() bool { return balance >= 0 }

func KnownName() bool { return last == nil || last == Command(Deposit{2}) || last.Name() == "reset" }
