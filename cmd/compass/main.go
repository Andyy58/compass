// Command compass indexes a Go repository and serves it to coding agents over MCP.
//
// Subcommands arrive with the M1 steps: index (step 1), callers/callees/implementations/symbol (step 6),
// explore (step 7), serve (step 8), eval (step 9).
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
)

const usage = `usage: compass <command> [flags]

Commands:
  index [-v] [dir]                 index the Go module at dir (default ".") and report its packages
  explore [-n 20] [-budget 2000] "<text>"  find declarations by keyword
  symbol <name>                    a symbol's declaration, doc, members and source
  callers [-depth n] <name>        who calls a function or method (-calls-only: no value references)
  callees [-depth n] <name>        what a function or method calls (-values: with value references)
  implementations <name>           implements and dispatch relations of a type, interface or method

A name is a full ID (example.com/shop/auth#Store.Get), one without the module (auth#Store.Get),
pkgname.Name (auth.Store.Get), Type.Method or a bare name. Query commands read the index of -repo
(default ".").
`

func main() {
	os.Exit(run(os.Args[1:]))
}

// run dispatches to a subcommand and returns the process exit code. Only index catches Ctrl+C, to stop cleanly;
// the query commands do not watch a context, so an interrupt ends them at once.
func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	switch args[0] {
	case "index":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		return runIndex(ctx, args[1:])
	case "explore", "symbol", "callers", "callees", "implementations":
		return runQuery(args[0], args[1:])
	default:
		fmt.Fprintf(os.Stderr, "compass: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}
