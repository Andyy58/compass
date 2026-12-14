package indexer

import (
	"context"
	"runtime"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/andyy58/compass/internal/extract"
	"github.com/andyy58/compass/internal/link"
	"github.com/andyy58/compass/internal/load"
	"github.com/andyy58/compass/internal/model"
	"github.com/andyy58/compass/internal/store"
)

// Options says what to index and where to write it.
type Options struct {
	Dir       string   // module root: the folder holding go.mod
	Patterns  []string // package patterns; nil or empty means "./..."
	IndexPath string   // where to write the index; "" means store.DefaultPath(Dir)
}

// Result is what an index run produced: the loaded packages, their facts and the global rows, all written to
// IndexPath.
type Result struct {
	IndexPath  string               // where the index was written
	Load       load.Result          // the packages loaded, each with its status
	Facts      []model.PackageFacts // index for index with Load.Packages
	Implements []model.Implements   // implements and dispatch rows, from every package at once
	// ExternalLinks counts dispatch rows dropped because an end is outside the module (implements rows join two
	// module symbols, so none are dropped).
	ExternalLinks int
	Elapsed       time.Duration // wall time of the whole run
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

// Links returns the number of implements rows and of dispatch rows.
func (r Result) Links() (implements, dispatches int) {
	for _, row := range r.Implements {
		switch row.Rel {
		case model.RelImplements:
			implements++
		case model.RelDispatch:
			dispatches++
		}
	}
	return implements, dispatches
}

// Index runs the pipeline over the module at opts.Dir: load, extract every package in parallel, link all of
// them, then write the index, replacing any index already at the path.
func Index(ctx context.Context, opts Options) (Result, error) {
	patterns := opts.Patterns
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	indexPath := opts.IndexPath
	if indexPath == "" {
		var err error
		if indexPath, err = store.DefaultPath(opts.Dir); err != nil {
			return Result{}, err
		}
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
	rows, external := link.Implements(loaded.Packages, loaded.InModule())
	res := Result{IndexPath: indexPath, Load: loaded, Facts: facts, Implements: rows, ExternalLinks: external}
	if err := store.Write(indexPath, res.index()); err != nil {
		return Result{}, err
	}
	res.Elapsed = time.Since(start)
	return res, nil
}

// index gathers what store writes.
func (r Result) index() model.Index {
	idx := model.Index{Module: r.Load.Module, Root: r.Load.Root, IndexedAt: time.Now(), Facts: r.Facts, Implements: r.Implements}
	for _, p := range r.Load.Packages {
		idx.Packages = append(idx.Packages, model.Package{Path: p.Path, Name: p.Name, Dir: p.Dir,
			Status: string(p.Status), Errors: p.Errors})
		for _, f := range p.Files {
			file := model.File{Path: f.Path, Pkg: p.Path, Hash: f.Hash, Size: f.Size}
			if !f.ModTime.IsZero() {
				file.MTime = f.ModTime.UnixNano()
			}
			idx.Files = append(idx.Files, file)
		}
	}
	slices.SortFunc(idx.Files, func(a, b model.File) int { return strings.Compare(a.Path, b.Path) })
	return idx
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
