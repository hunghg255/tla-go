// Package tlago holds what tla-go needs at run time from its own source.
// The command is in cmd/tla-go; models import the tla package.
package tlago

import _ "embed"

// TlaSource is the source of the tla package, copied next to a model when
// tla-go replays a counterexample on the compiled Go code.
//
//go:embed tla/tla.go
var TlaSource string
