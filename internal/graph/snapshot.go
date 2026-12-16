package graph

import (
	"strings"

	"github.com/andyy58/compass/internal/model"
)

// Snapshot is the index in memory, shaped for walking: every symbol ID numbered densely, and for each node its
// edges as ranges of flat arrays (CSR: one edge array per direction, plus offsets). Node numbers and file
// indexes are only meaningful inside one Snapshot. Read-only once built, so it is safe to share across goroutines.
type Snapshot struct {
	Module    string // module path from go.mod
	Root      string // absolute repo root the paths are relative to
	IndexPath string // the index it was built from, for the columns it leaves in SQLite

	files  []string            // interned paths, sorted; Edge.File and Node.File index it
	nodes  []Node              // 0..rows-1 have a symbol row, sorted by ID; rowless IDs follow, in scan order
	rows   int                 // how many nodes have a symbol row
	byID   map[string]int32    // every node
	byQual map[string][]int32  // the ID after '#' → nodes with a row, ascending
	byLast map[string][]int32  // the symbol's name → nodes with a row, ascending
	pkgs   map[string][]string // package name → import paths with that name, sorted

	out, in         csr[Edge]  // uses kept for queries, by source and by target
	implOut, implIn csr[int32] // implements: type → interfaces, interface → types
	dispOut, dispIn csr[int32] // dispatches_to: interface method → concrete methods, and back
}

// Node is one symbol ID. A node with no row (a use pointing into a package that failed to load) has only its ID.
type Node struct {
	ID     model.SymbolID
	Kind   model.Kind // "" without a row; one of the model constants, so it shares their bytes
	HasRow bool
	Parent int32 // node of the owning type; -1 if none
	File   int32 // index into the Snapshot's files; -1 without a row
	Start  int32 // first line of the declaration
	End    int32 // last line of the declaration
}

// Pkg is the import path of the node's package: its ID up to '#'.
func (n Node) Pkg() string {
	id := string(n.ID)
	return id[:strings.IndexByte(id, '#')]
}

// Edge is one stored use seen from one end: Other is the node at the far end (the target on an outgoing edge, the
// source on an incoming one).
type Edge struct {
	Other int32
	File  int32 // index into the Snapshot's files
	Line  int32
	how   uint8 // howCall, howIfaceCall or howValue
}

// How says what kind of use the edge is: call, iface_call, or other (kept only as a value reference to a
// function or method).
func (e Edge) How() model.How {
	switch e.how {
	case howCall:
		return model.HowCall
	case howIfaceCall:
		return model.HowIfaceCall
	}
	return model.HowOther
}

// Edges store how as a byte.
const (
	howCall uint8 = iota + 1
	howIfaceCall
	howValue // an other use, kept only when it is a value reference to a function or method
)

// howCode returns h's byte, or 0 for a use queries do not read.
func howCode(h model.How) uint8 {
	switch h {
	case model.HowCall:
		return howCall
	case model.HowIfaceCall:
		return howIfaceCall
	case model.HowOther:
		return howValue
	}
	return 0
}

// csr holds, for nodes 0..n-1, node i's items at items[off[i]:off[i+1]].
type csr[T any] struct {
	off   []int32
	items []T
}

func (c csr[T]) of(i int32) []T { return c.items[c.off[i]:c.off[i+1]] }

// Every slice a Snapshot returns is shared with it: callers must not modify one.

// Rows is the number of nodes with a symbol row: nodes 0..Rows()-1, in ID order.
func (s *Snapshot) Rows() int { return s.rows }

// Len is the number of nodes, rowless ones included.
func (s *Snapshot) Len() int { return len(s.nodes) }

// Node returns node i.
func (s *Snapshot) Node(i int32) Node { return s.nodes[i] }

// Lookup returns the node of the full ID id.
func (s *Snapshot) Lookup(id model.SymbolID) (int32, bool) {
	i, ok := s.byID[string(id)]
	return i, ok
}

// ByQualified returns the nodes with a row whose ID after '#' is q ("MemStore.Get"), ascending.
func (s *Snapshot) ByQualified(q string) []int32 { return s.byQual[q] }

// ByName returns the nodes with a row whose symbol is named name ("Get"), ascending.
func (s *Snapshot) ByName(name string) []int32 { return s.byLast[name] }

// PackagesNamed returns the import paths of the packages named name ("auth"), sorted.
func (s *Snapshot) PackagesNamed(name string) []string { return s.pkgs[name] }

// File returns the path of file index f, relative to Root.
func (s *Snapshot) File(f int32) string { return s.files[f] }

// Out returns node i's outgoing uses, sorted by target ID, file, line and how.
func (s *Snapshot) Out(i int32) []Edge { return s.out.of(i) }

// In returns node i's incoming uses, sorted by source node (nodes with a row are in ID order), file, line and how.
func (s *Snapshot) In(i int32) []Edge { return s.in.of(i) }

// Implements returns the interfaces type i implements, sorted by ID.
func (s *Snapshot) Implements(i int32) []int32 { return s.implOut.of(i) }

// ImplementedBy returns, for an interface, the types that implement it, sorted by ID.
func (s *Snapshot) ImplementedBy(i int32) []int32 { return s.implIn.of(i) }

// DispatchesTo returns, for an interface method, the concrete methods a call to it may run, sorted by ID.
func (s *Snapshot) DispatchesTo(i int32) []int32 { return s.dispOut.of(i) }

// DispatchedFrom returns, for a concrete method, the interface methods whose calls may run it, sorted by ID.
func (s *Snapshot) DispatchedFrom(i int32) []int32 { return s.dispIn.of(i) }
