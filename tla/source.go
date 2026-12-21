package tla

import _ "embed"

// Source is the source of this package (tla.go), which tla-go copies next
// to a model when it replays a counterexample on the compiled Go code.
//
//go:embed tla.go
var Source string
