package indexer

import (
	"context"
	"time"

	"github.com/andyy58/compass/internal/load"
)

// Options says what to index.
type Options struct {
	Dir      string   // module root: the folder holding go.mod
	Patterns []string // package patterns; nil or empty means "./..."
}

// Result is what an index run produced. For now that is the loaded packages; steps 2–5 add facts and the
// written index.
type Result struct {
	Load    load.Result   // the packages loaded, each with its status
	Elapsed time.Duration // wall time of the whole run
}

// Index runs the pipeline over the module at opts.Dir. For now the pipeline is only the load step; extract,
// link and store are added here by steps 2–5.
func Index(ctx context.Context, opts Options) (Result, error) {
	patterns := opts.Patterns
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	start := time.Now()
	loaded, err := load.Load(ctx, opts.Dir, patterns)
	if err != nil {
		return Result{}, err
	}
	return Result{Load: loaded, Elapsed: time.Since(start)}, nil
}
