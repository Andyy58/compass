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

// runQuery runs a search or structural query against the index of -repo and
// returns the exit code: 1 for an error (no index, an unknown or ambiguous name), 2 for bad usage.
func runQuery(cmd string, args []string) int {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	repo := fs.String("repo", ".", "the repository whose index to read")
	indexPath := fs.String("index", "", "read the index here instead of the user cache folder")
	arg := "<name>"
	var opts queryOptions
	switch cmd {
	case "explore":
		arg = `"<text>"`
		fs.IntVar(&opts.limit, "n", 20, "maximum number of hits")
		fs.IntVar(&opts.budget, "budget", 2000, "output budget in estimated tokens (four characters each)")
	case "callers":
		fs.IntVar(&opts.depth, "depth", 1, "levels of callers to walk (no maximum; at most 50 results are shown)")
		fs.BoolVar(&opts.callsOnly, "calls-only", false, "leave out value references (a function passed as a value)")
	case "callees":
		fs.IntVar(&opts.depth, "depth", 1, "levels of callees to walk (no maximum; at most 50 results are shown)")
		fs.BoolVar(&opts.values, "values", false, "include the functions and methods referenced as values")
	}
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: compass %s [flags] %s\n\n", cmd, arg)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 || (cmd == "explore" && (opts.limit <= 0 || opts.budget <= 0)) {
		fs.Usage()
		return 2
	}
	if err := writeQuery(cmd, fs.Arg(0), *repo, *indexPath, opts); err != nil {
		fmt.Fprintf(os.Stderr, "compass: %v\n", err)
		return 1
	}
	return 0
}

type queryOptions struct {
	depth, limit, budget int
	callsOnly, values    bool
}

func writeQuery(cmd, name, repo, indexPath string, opts queryOptions) error {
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
	if cmd == "explore" {
		result, err := query.Explore(s, name, query.ExploreOptions{Limit: opts.limit})
		if err != nil {
			return err
		}
		return render.Explore(os.Stdout, s.Module, result, opts.budget)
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
		c, err := query.Callers(s, id, query.CallersOptions{Depth: opts.depth, CallsOnly: opts.callsOnly})
		if err != nil {
			return err
		}
		return render.Calls(os.Stdout, s.Module, "callers", c)
	case "callees":
		c, err := query.Callees(s, id, query.CalleesOptions{Depth: opts.depth, Values: opts.values})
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
