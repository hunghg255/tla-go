// want: pass 2
// tlc: skip (interfaces are not translated to TLA+)
package m

// UserID(1) and OrderID(1) are two keys: a key in an interface goes by its
// type too.

type UserID int
type OrderID int

var m = map[any]bool{}

func Add() { m[UserID(1)], m[OrderID(1)] = true, true }

func Two() bool { return len(m) == 0 || len(m) == 2 && !m[1] }
