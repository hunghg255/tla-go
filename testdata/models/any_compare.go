// want: pass 2
// tlc: skip (interfaces are not translated to TLA+)
package m

// UserID(1) and OrderID(1) differ in an interface, because their types do.

type UserID int
type OrderID int

var last any

func Set() { last = UserID(1) }

func Never() bool { return last == nil || last != any(OrderID(1)) }
