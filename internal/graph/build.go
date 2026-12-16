package graph

import (
	"fmt"
	"slices"
	"strings"

	"github.com/andyy58/compass/internal/model"
	"github.com/andyy58/compass/internal/store"
)

// Load builds the Snapshot of the index at path. Rows are streamed from the store and folded in as they arrive,
// so the whole row list is never in memory alongside the Snapshot (decisions.md, 2026-12-14). Only the uses
// queries read are kept: calls, interface calls, and other uses whose target is a function or method (value
// references such as s.HandleLogin passed to a router).
func Load(path string) (*Snapshot, error) {
	r, err := store.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	meta, err := r.Meta()
	if err != nil {
		return nil, err
	}
	b := &builder{
		s: &Snapshot{Module: meta.Module, Root: meta.Root, IndexPath: path,
			byID: map[string]int32{}, byQual: map[string][]int32{}, byLast: map[string][]int32{},
			pkgs: map[string][]string{}},
		fileIdx: map[string]int32{},
	}
	steps := []func() error{
		func() error { return r.Packages(b.pkg) },
		func() error { return r.Files(func(f model.File) error { b.file(f.Path); return nil }) },
		func() error { return r.Symbols(b.symbol) },
		func() error { b.missingParents(); return nil },
		func() error { return r.Uses(b.use) },
		func() error { return r.Implements(b.implements) },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return nil, fmt.Errorf("graph: %w", err)
		}
	}
	return b.finish(), nil
}

// builder holds what is needed only while building: file lookups, and the kept uses and implements rows as
// (source node, edge) pairs until the node count is final.
type builder struct {
	s       *Snapshot
	fileIdx map[string]int32
	src     []int32 // source node of each kept use, parallel to edges
	edges   []Edge  // kept uses in scan order, Other = target
	impl    [2][]int32
	disp    [2][]int32 // [0] from nodes, [1] to nodes
	orphans []orphan   // symbols whose parent has no row of its own, resolved once all rows are numbered
}

type orphan struct {
	child  int32
	parent model.SymbolID
}

func (b *builder) pkg(p model.Package) error {
	b.s.pkgs[p.Name] = append(b.s.pkgs[p.Name], p.Path) // rows arrive sorted by path
	return nil
}

// file returns the index of path, adding it if it is new. Every path should be in the files table; one that is
// not is added rather than lost.
func (b *builder) file(path string) int32 {
	if i, ok := b.fileIdx[path]; ok {
		return i
	}
	i := int32(len(b.s.files))
	b.s.files = append(b.s.files, path)
	b.fileIdx[path] = i
	return i
}

func (b *builder) symbol(sym model.Symbol) error {
	kind, ok := internKind(sym.Kind)
	if !ok {
		return fmt.Errorf("symbol %s has unknown kind %q", sym.ID, sym.Kind)
	}
	id := string(sym.ID)
	name := sym.Name
	if strings.HasSuffix(id, name) {
		name = id[len(id)-len(name):] // share the ID's bytes
	}
	i := b.add(id)
	parent := int32(-1)
	if sym.Parent != "" {
		if p, ok := b.s.byID[string(sym.Parent)]; ok { // "pkg#T" sorts before "pkg#T.M"
			parent = p
		} else {
			b.orphans = append(b.orphans, orphan{i, sym.Parent})
		}
	}
	b.s.nodes[i] = Node{ID: sym.ID, Kind: kind, HasRow: true, Parent: parent, File: b.file(sym.File),
		Start: int32(sym.StartLine), End: int32(sym.EndLine)}
	b.s.rows++
	qual := id[strings.IndexByte(id, '#')+1:]
	b.s.byQual[qual] = append(b.s.byQual[qual], i)
	b.s.byLast[name] = append(b.s.byLast[name], i)
	return nil
}

// missingParents gives each parent with no row a rowless node. It runs after the last symbol, so rowless nodes
// still come after every node with a row.
func (b *builder) missingParents() {
	for _, o := range b.orphans {
		b.s.nodes[o.child].Parent = b.node(o.parent)
	}
	b.orphans = nil
}

// node returns the node of id, giving an ID with no symbol row a node of its own (design rule 3: a use may
// point at a symbol that was not extracted).
func (b *builder) node(id model.SymbolID) int32 {
	if i, ok := b.s.byID[string(id)]; ok {
		return i
	}
	i := b.add(string(id))
	b.s.nodes[i] = Node{ID: id, Parent: -1, File: -1}
	return i
}

func (b *builder) add(id string) int32 {
	i := int32(len(b.s.nodes))
	b.s.nodes = append(b.s.nodes, Node{})
	b.s.byID[id] = i
	return i
}

func (b *builder) use(u model.Use) error {
	how := howCode(u.How)
	if how == 0 {
		return fmt.Errorf("use %s -> %s has unknown how %q", u.From, u.To, u.How)
	}
	if how == howValue {
		to, ok := b.s.byID[string(u.To)]
		if !ok || !isFunc(b.s.nodes[to].Kind) {
			return nil // a field read, a type mention, or a target of unknown kind: no query reads it
		}
	}
	to := b.node(u.To)
	b.src = append(b.src, b.node(u.From))
	b.edges = append(b.edges, Edge{Other: to, File: b.file(u.File), Line: int32(u.Line), how: how})
	return nil
}

func (b *builder) implements(im model.Implements) error {
	pairs := &b.impl
	switch im.Rel {
	case model.RelImplements:
	case model.RelDispatch:
		pairs = &b.disp
	default:
		return fmt.Errorf("implements row %s -> %s has unknown rel %q", im.From, im.To, im.Rel)
	}
	pairs[0] = append(pairs[0], b.node(im.From))
	pairs[1] = append(pairs[1], b.node(im.To))
	return nil
}

// finish builds the CSR arrays now that every node is numbered. Groups keep scan order, so each node's edges
// stay sorted as the store sent them.
func (b *builder) finish() *Snapshot {
	s, n := b.s, len(b.s.nodes)
	if slices.IsSorted(b.src) { // every source has a row: the scan order is already node order
		s.out = csr[Edge]{off: offsets(n, b.src), items: b.edges}
	} else {
		s.out = group(n, b.src, b.edges)
	}
	b.src, b.edges = nil, nil
	// Incoming edges: walk the outgoing ones node by node, so each target's sources come in node order.
	s.in = csr[Edge]{off: make([]int32, n+1), items: make([]Edge, len(s.out.items))}
	for _, e := range s.out.items {
		s.in.off[e.Other+1]++
	}
	prefixSum(s.in.off)
	next := slices.Clone(s.in.off[:n])
	for from := range int32(n) {
		for _, e := range s.out.of(from) {
			to := e.Other
			e.Other = from
			s.in.items[next[to]] = e
			next[to]++
		}
	}
	s.implOut = group(n, b.impl[0], b.impl[1])
	s.implIn = group(n, b.impl[1], b.impl[0])
	s.dispOut = group(n, b.disp[0], b.disp[1])
	s.dispIn = group(n, b.disp[1], b.disp[0])
	return s
}

// offsets counts keys into n ranges: range k is [off[k], off[k+1]).
func offsets(n int, keys []int32) []int32 {
	off := make([]int32, n+1)
	for _, k := range keys {
		off[k+1]++
	}
	prefixSum(off)
	return off
}

func prefixSum(off []int32) {
	for k := 1; k < len(off); k++ {
		off[k] += off[k-1]
	}
}

// group places items[i] in range keys[i] (a stable counting sort): node k's items, in input order, are
// items[off[k]:off[k+1]].
func group[T any](n int, keys []int32, items []T) csr[T] {
	off := offsets(n, keys)
	next := slices.Clone(off[:n])
	out := make([]T, len(items))
	for i, k := range keys {
		out[next[k]] = items[i]
		next[k]++
	}
	return csr[T]{off: off, items: out}
}

// internKind returns the model constant equal to k, so a node's kind shares the constant's bytes rather than a
// copy per row.
func internKind(k model.Kind) (model.Kind, bool) {
	for _, c := range []model.Kind{model.KindFunc, model.KindMethod, model.KindStruct, model.KindInterface,
		model.KindType, model.KindIfaceMethod, model.KindField, model.KindVar, model.KindConst} {
		if k == c {
			return c, true
		}
	}
	return "", false
}

// isFunc reports whether a symbol of kind k can be run: a value reference to it is kept.
func isFunc(k model.Kind) bool {
	return k == model.KindFunc || k == model.KindMethod || k == model.KindIfaceMethod
}
