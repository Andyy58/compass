package indexer

import (
	"context"
	"runtime"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/andyy58/compass/internal/extract"
	"github.com/andyy58/compass/internal/load"
	"github.com/andyy58/compass/internal/model"
)

// Options says what to index.
type Options struct {
	Dir      string   // module root: the folder holding go.mod
	Patterns []string // package patterns; nil or empty means "./..."
}

// Result is what an index run produced: the loaded packages and their facts. Steps 4–5 add implements and
// the written index.
type Result struct {
	Load    load.Result          // the packages loaded, each with its status
	Facts   []model.PackageFacts // index for index with Load.Packages
	Elapsed time.Duration        // wall time of the whole run
}

// Symbols returns the number of symbol rows across all packages.
func (r Result) Symbols() int {
	n := 0
	for _, f := range r.Facts {
		n += len(f.Symbols)
	}
	return n
}

// Uses returns the number of use rows across all packages, and the number of uses of symbols outside the
// module, which were dropped.
func (r Result) Uses() (kept, external int) {
	for _, f := range r.Facts {
		kept += len(f.Uses)
		external += f.ExternalUses
	}
	return kept, external
}

// Index runs the pipeline over the module at opts.Dir: load, then extract every package in parallel. Link and
// store are added here by steps 4–5.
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
	facts, err := extractAll(ctx, loaded)
	if err != nil {
		return Result{}, err
	}
	return Result{Load: loaded, Facts: facts, Elapsed: time.Since(start)}, nil
}

// extractAll runs extract on every package, at most one goroutine per CPU. Each goroutine writes only its own
// slot of the result, and extract reads nothing shared but the loaded packages, so no locking is needed.
func extractAll(ctx context.Context, loaded load.Result) ([]model.PackageFacts, error) {
	facts := make([]model.PackageFacts, len(loaded.Packages))
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(runtime.GOMAXPROCS(0))
	owns := loaded.InModule() // read-only once built, so shared safely
	for i, p := range loaded.Packages {
		g.Go(func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			facts[i] = extract.Package(p, owns)
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	return facts, nil
}
