// want: unsupported
// tlc: skip (interfaces are not translated to TLA+)
package m

// In Go these differ, because their types do.

type UserID int
type OrderID int

var last any

func Set() { last = UserID(1) }

func Never() bool { return last == nil || last != any(OrderID(1)) }
