// Command compass indexes a Go repository and serves it to coding agents over MCP.
//
// Subcommands arrive with the M1 steps: index (step 1), callers/callees/implementations/symbol (step 6),
// explore (step 7), serve (step 8), eval (step 9).
package main

import (
	"fmt"
	"os"
)

const usage = `usage: compass <command> [flags]

Commands are added as the M1 steps land (see docs/plans/m1.md).
`

func main() {
	fmt.Fprint(os.Stderr, usage)
	os.Exit(2)
}
