// want: unsupported
// tlc: skip (interfaces are not translated to TLA+)
package m

// UserID(1) and OrderID(1) are two keys in Go. tla-go does not keep the type
// of what an interface holds, so it stops instead of merging them.

type UserID int
type OrderID int

var m = map[any]bool{}

func Add() { m[UserID(1)], m[OrderID(1)] = true, true }

func One() bool { return len(m) < 2 }
