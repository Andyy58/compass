package query

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/andyy58/compass/internal/graph"
	"github.com/andyy58/compass/internal/model"
)

// MaxResults caps the hits of one callers or callees query; what was cut is counted in Calls.More.
const MaxResults = 50

// CallersOptions shape a callers query.
type CallersOptions struct {
	Depth     int  // levels to walk; 0 or less means 1. No maximum: MaxResults bounds the output.
	CallsOnly bool // leave out value references (a function passed as a value)
}

// CalleesOptions shape a callees query.
type CalleesOptions struct {
	Depth  int  // levels to walk; 0 or less means 1. No maximum: MaxResults bounds the output.
	Values bool // include the functions and methods referenced as values
}

// Callers returns who calls id, a full ID with a row (Resolve a name first; *NotFoundError otherwise). id must be
// a function or method. A direct call is a hit; so is an interface call to id when id is an interface
// method. When id is a concrete method that interface methods dispatch to, their callers are hits marked Via
// the interface method: an interface call and its dispatch count as one level. Value references to id (or to
// those interface methods) are hits marked AsValue unless CallsOnly is set.
func Callers(s *graph.Snapshot, id model.SymbolID, opts CallersOptions) (Calls, error) {
	x, err := runnable(s, id, "callers")
	if err != nil {
		return Calls{}, err
	}
	step := func(t int32) []seed {
		var out []seed
		add := func(e graph.Edge, via int32) {
			switch {
			case e.How() == model.HowOther && opts.CallsOnly:
			case e.How() == model.HowOther, via < 0, e.How() == model.HowIfaceCall:
				out = append(out, seed{via: via, edge: e})
			}
		}
		for _, e := range s.In(t) {
			add(e, -1)
		}
		for _, m := range s.DispatchedFrom(t) {
			for _, e := range s.In(m) {
				add(e, m)
			}
		}
		return out
	}
	return walk(s, x, opts.Depth, step), nil
}

// Callees returns what id calls; id is a full ID with a row (*NotFoundError otherwise) of a function or method
// with a body (an interface method is an error pointing to Implementations). A call to an interface method is one hit carrying, in Dispatch, the concrete
// methods it may run; the walk goes on from those methods, so an interface call and its dispatch count as one
// level. Value references are hits marked AsValue only if Values is set; one to an interface method (i.M)
// carries its dispatch the same way.
func Callees(s *graph.Snapshot, id model.SymbolID, opts CalleesOptions) (Calls, error) {
	x, err := runnable(s, id, "callees")
	if err != nil {
		return Calls{}, err
	}
	step := func(t int32) []seed {
		var out []seed
		for _, e := range s.Out(t) {
			if e.How() == model.HowOther && !opts.Values {
				continue
			}
			// An interface method, called or taken as a value (i.M), runs one of its dispatch targets.
			out = append(out, seed{via: -1, edge: e, dispatch: s.DispatchesTo(e.Other)})
		}
		return out
	}
	return walk(s, x, opts.Depth, step), nil
}

// runnable returns the node of id, or an error if id is unknown or not a function or method.
func runnable(s *graph.Snapshot, id model.SymbolID, what string) (int32, error) {
	x, ok := s.Lookup(id)
	if !ok || !s.Node(x).HasRow {
		return 0, &NotFoundError{Name: string(id)}
	}
	switch k := s.Node(x).Kind; {
	case k == model.KindIfaceMethod && what == "callees":
		return 0, fmt.Errorf("%s is an interface method: it has no body to call anything; try implementations for "+
			"the methods it dispatches to, then callees of those", id)
	case k == model.KindFunc, k == model.KindMethod, k == model.KindIfaceMethod:
		return x, nil
	default:
		return 0, fmt.Errorf("%s is a %s: %s are for functions and methods; try symbol or implementations",
			id, k, what)
	}
}

// seed is one use found from a node on the walk: edge.Other is the hit, an `other` edge a value reference.
type seed struct {
	via      int32 // -1 if none
	edge     graph.Edge
	dispatch []int32 // callees: the interface method's dispatch targets, where the walk goes on from
}

// front is a node the walk goes on from, with the path that reached it.
type front struct {
	node int32
	path []model.SymbolID
}

// hitKey is what makes two hits one: the same symbol reached the same way.
type hitKey struct {
	node, via int32
	asValue   bool
}

// walk runs step breadth-first from x for depth levels and returns the hits, the closest first, capped at
// MaxResults. A node is expanded once (a visited set stops cycles); below the first level a node already
// visited is not listed again. At the first level it is (a recursive function is its own caller). A hit
// found from two predecessors keeps the first, in walk order, as its path and sites; those come from one
// predecessor's In or Out range, already in file and line order.
//
// The level that reaches MaxResults is finished (its hits sort by ID, so it must be whole) and the walk stops
// there: More counts what that level cut. If a level remains, probe looks for one new hit in it; finding one
// adds it to More and makes More a lower bound.
func walk(s *graph.Snapshot, x int32, depth int, step func(int32) []seed) Calls {
	if depth < 1 {
		depth = 1
	}
	visited := map[int32]bool{x: true}
	frontier := []front{{node: x}}
	var hits []Hit
	out := Calls{Of: ref(s, x)}
	for d := 1; d <= depth && len(frontier) > 0; d++ {
		var level []Hit
		var pred []int32 // predecessor node of each level hit
		index := map[hitKey]int{}
		var next []front
		for _, f := range frontier {
			for _, sd := range step(f.node) {
				node, asValue := sd.edge.Other, sd.edge.How() == model.HowOther
				if d > 1 && visited[node] {
					continue
				}
				site := Site{File: s.File(sd.edge.File), Line: int(sd.edge.Line)}
				k := hitKey{node, sd.via, asValue}
				if j, ok := index[k]; ok {
					// Sites from one predecessor arrive sorted; two uses on one line are one site.
					if ss := level[j].Sites; pred[j] == f.node && ss[len(ss)-1] != site {
						level[j].Sites = append(ss, site)
					}
					continue
				}
				h := Hit{Ref: ref(s, node), Depth: d, Path: f.path, AsValue: asValue,
					Dispatch: refs(s, sd.dispatch), Sites: []Site{site}}
				if sd.via >= 0 {
					h.Via = s.Node(sd.via).ID
				}
				index[k] = len(level)
				level = append(level, h)
				pred = append(pred, f.node)
				if d == depth {
					continue // no level follows: no frontier to build
				}
				path := append(slices.Clip(f.path), s.Node(node).ID)
				if len(sd.dispatch) == 0 {
					next = append(next, front{node, path})
				}
				for _, t := range sd.dispatch {
					next = append(next, front{t, append(slices.Clip(path), s.Node(t).ID)})
				}
			}
		}
		frontier = nil
		for _, f := range next {
			if !visited[f.node] {
				visited[f.node] = true
				frontier = append(frontier, f)
			}
		}
		for k := range index {
			visited[k.node] = true // an interface method listed with its dispatch is not listed again
		}
		slices.SortStableFunc(level, compareHits)
		hits = append(hits, level...)
		if len(hits) >= MaxResults {
			if d < depth && probe(frontier, visited, step) {
				out.More, out.MoreAtLeast = 1, true
			}
			break
		}
	}
	out.Hits = hits
	if len(hits) > MaxResults {
		out.Hits = slices.Clone(hits[:MaxResults]) // not the whole crossing level's array
		out.More += len(hits) - MaxResults
	}
	return out
}

// probe reports whether the level after the one walked last holds a hit: a use, from the frontier, of a node
// not yet visited. If it holds none, no level after it does either: the walk only goes on from new hits.
func probe(frontier []front, visited map[int32]bool, step func(int32) []seed) bool {
	for _, f := range frontier {
		for _, sd := range step(f.node) {
			if !visited[sd.edge.Other] {
				return true
			}
		}
	}
	return false
}

// compareHits orders hits of one level by ID, first site, then via and as-value.
func compareHits(a, b Hit) int {
	return cmp.Or(cmp.Compare(a.ID, b.ID), cmp.Compare(a.Sites[0].File, b.Sites[0].File),
		cmp.Compare(a.Sites[0].Line, b.Sites[0].Line), cmp.Compare(a.Via, b.Via), compareBool(a.AsValue, b.AsValue))
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case !a:
		return -1
	}
	return 1
}
