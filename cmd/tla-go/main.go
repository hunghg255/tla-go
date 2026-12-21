// Command tla-go formally verifies Go code: it checks every state a Go
// model can reach, every order of calls, and every interleaving of calls
// at tla.Yield points.
package main

import (
	"os"

	"github.com/hunghg255/tla-go/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdout, os.Stderr))
}
