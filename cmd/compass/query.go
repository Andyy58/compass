package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/andyy58/compass/internal/graph"
	"github.com/andyy58/compass/internal/query"
	"github.com/andyy58/compass/internal/render"
	"github.com/andyy58/compass/internal/store"
)

// runQuery runs `compass symbol|callers|callees|implementations [flags] <name>` against the index of -repo and
// returns the exit code: 1 for an error (no index, an unknown or ambiguous name), 2 for bad usage.
func runQuery(cmd string, args []string) int {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	repo := fs.String("repo", ".", "the repository whose index to read")
	indexPath := fs.String("index", "", "read the index here instead of the user cache folder")
	depth := 1
	var callsOnly, values bool
	switch cmd {
	case "callers":
		fs.IntVar(&depth, "depth", 1, "levels of callers to walk (no maximum; at most 50 results are shown)")
		fs.BoolVar(&callsOnly, "calls-only", false, "leave out value references (a function passed as a value)")
	case "callees":
		fs.IntVar(&depth, "depth", 1, "levels of callees to walk (no maximum; at most 50 results are shown)")
		fs.BoolVar(&values, "values", false, "include the functions and methods referenced as values")
	}
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: compass %s [flags] <name>\n\n", cmd)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	if err := query1(cmd, fs.Arg(0), *repo, *indexPath, depth, callsOnly, values); err != nil {
		fmt.Fprintf(os.Stderr, "compass: %v\n", err)
		return 1
	}
	return 0
}

// query1 loads the Snapshot, resolves name and writes the answer to cmd to stdout.
func query1(cmd, name, repo, indexPath string, depth int, callsOnly, values bool) error {
	if indexPath == "" {
		p, err := store.DefaultPath(repo)
		if err != nil {
			return err
		}
		indexPath = p
	}
	s, err := graph.Load(indexPath)
	if err != nil {
		return err
	}
	id, err := query.Resolve(s, name)
	if err != nil {
		return err
	}
	switch cmd {
	case "symbol":
		info, err := query.Symbol(s, id)
		if err != nil {
			return err
		}
		return render.Symbol(os.Stdout, s.Module, info)
	case "callers":
		c, err := query.Callers(s, id, query.CallersOptions{Depth: depth, CallsOnly: callsOnly})
		if err != nil {
			return err
		}
		return render.Calls(os.Stdout, s.Module, "callers", c)
	case "callees":
		c, err := query.Callees(s, id, query.CalleesOptions{Depth: depth, Values: values})
		if err != nil {
			return err
		}
		return render.Calls(os.Stdout, s.Module, "callees", c)
	default:
		im, err := query.Implementations(s, id)
		if err != nil {
			return err
		}
		return render.Implementations(os.Stdout, s.Module, im)
	}
}
