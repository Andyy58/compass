package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/andyy58/compass/internal/indexer"
	"github.com/andyy58/compass/internal/load"
)

// statusOrder is the order statuses appear in the summary's counts.
var statusOrder = []load.Status{load.StatusOK, load.StatusTypeErrors, load.StatusParseError, load.StatusLoadFailed}

// runIndex runs `compass index [-v] [-index path] [dir]` and returns the exit code. Broken packages are not an
// error.
func runIndex(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("index", flag.ContinueOnError)
	verbose := fs.Bool("v", false, "list each package with its status, files and errors")
	indexPath := fs.String("index", "", "write the index here instead of the user cache folder")
	fs.Usage = func() {
		fmt.Fprint(os.Stderr, "usage: compass index [-v] [-index path] [dir]\n\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		fs.Usage()
		return 2
	}
	dir := "."
	if fs.NArg() == 1 {
		dir = fs.Arg(0)
	}
	res, err := indexer.Index(ctx, indexer.Options{Dir: dir, IndexPath: *indexPath})
	if err != nil {
		fmt.Fprintf(os.Stderr, "compass: %v\n", err)
		return 1
	}
	writeSummary(os.Stdout, res)
	fmt.Fprintf(os.Stdout, "index: %s\n", res.IndexPath)
	if *verbose {
		writePackages(os.Stdout, res.Load.Packages)
	}
	return 0
}

// writeSummary writes one line: the module, its package count by status, its symbol and use counts (with the
// uses outside the module dropped), its implements and dispatch counts (with the rows dropped for an end outside
// the module), and the elapsed time.
func writeSummary(w io.Writer, res indexer.Result) {
	pkgs := res.Load.Packages
	elapsed := res.Elapsed.Round(time.Millisecond)
	if len(pkgs) == 0 {
		fmt.Fprintf(w, "%s: 0 packages, 0 symbols, 0 uses, 0 implements, 0 dispatches in %s\n", res.Load.Module,
			elapsed)
		return
	}
	count := make(map[load.Status]int)
	for _, p := range pkgs {
		count[p.Status]++
	}
	var parts []string
	for _, s := range statusOrder {
		if count[s] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", count[s], s))
		}
	}
	kept, external := res.Uses()
	impl, disp := res.Links()
	fmt.Fprintf(w, "%s: %d packages (%s), %d symbols, %d uses (%d external dropped), %d implements, "+
		"%d dispatches (%d external dropped) in %s\n", res.Load.Module, len(pkgs), strings.Join(parts, ", "),
		res.Symbols(), kept, external, impl, disp, res.ExternalLinks, elapsed)
}

// writePackages writes one aligned line per package (dir, status, files), each followed by its errors
// indented six spaces, every line of a multi-line error included.
func writePackages(w io.Writer, pkgs []load.Package) {
	dirWidth, statusWidth := 0, 0
	for _, p := range pkgs {
		dirWidth = max(dirWidth, len(p.Dir))
		statusWidth = max(statusWidth, len(p.Status))
	}
	for _, p := range pkgs {
		line := fmt.Sprintf("  %-*s%-*s%s", dirWidth+2, p.Dir, statusWidth+2, p.Status, strings.Join(p.FilePaths(), " "))
		fmt.Fprintln(w, strings.TrimRight(line, " ")) // a package with no files gets no trailing spaces
		for _, e := range p.Errors {
			for _, line := range strings.Split(e, "\n") {
				fmt.Fprintf(w, "      %s\n", line)
			}
		}
	}
}
