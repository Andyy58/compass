package query

import (
	"fmt"
	"strings"

	"github.com/andyy58/compass/internal/graph"
	"github.com/andyy58/compass/internal/model"
)

// Ref is a symbol as results show it: its ID and, when it has a row, its kind and where it is declared.
type Ref struct {
	ID     model.SymbolID
	Kind   model.Kind // "" without a row
	File   string     // relative to the repo root; "" without a row
	Line   int        // first line of the declaration; 0 without a row
	HasRow bool
}

// Site is where a use is written.
type Site struct {
	File string
	Line int
}

// Hit is one caller or callee: one symbol, reached one way (directly, through an interface method, or as a
// value), with every site of the uses that reach it from its predecessor on the walk.
type Hit struct {
	Ref
	Depth    int              // 1 for a direct caller or callee of the symbol asked about
	Path     []model.SymbolID // the symbols walked through between the one asked about and this hit, nearest first
	Via      model.SymbolID   // callers: the interface method whose call may run the predecessor; "" if direct
	AsValue  bool             // the use is a value reference, not a call
	Dispatch []Ref            // callees: for an interface method, the concrete methods its call may run
	Sites    []Site           // sorted by file and line
}

// Calls is the answer to callers or callees of Of: hits sorted by depth, ID and first site, at most the cap.
// The walk stops after the level that reaches the cap, so More counts the hits found and cut, not all there are:
// MoreAtLeast says that at least one level past it holds a hit, so there may be more than More.
type Calls struct {
	Of          Ref
	Hits        []Hit
	More        int
	MoreAtLeast bool // More is a lower bound ("N+ more")
}

// Impls is the answer to implementations of Of. Relation says what Items are to Of: "implemented by" (Of is an
// interface), "implements" (a type), "dispatches to" (an interface method) or "dispatched from" (a method).
type Impls struct {
	Of       Ref
	Relation string
	Items    []Ref // sorted by ID
}

// SymbolInfo is the answer to symbol: the full row, its members, and its source as it is on disk now.
type SymbolInfo struct {
	Symbol  model.Symbol
	Members []Ref    // symbols whose parent is this one, sorted by ID
	Stale   bool     // the indexed file may no longer match the source on disk
	Source  []string // lines Symbol.StartLine to EndLine of Root/File; nil when Note says why
	Note    string   // why Source is missing, "" otherwise
}

// NotFoundError is returned when a name matches no symbol.
type NotFoundError struct{ Name string }

func (e *NotFoundError) Error() string { return fmt.Sprintf("no symbol named %q", e.Name) }

// AmbiguousError is returned when a name matches several symbols at its most specific matching tier.
type AmbiguousError struct {
	Name       string
	Candidates []Ref // sorted by ID
}

func (e *AmbiguousError) Error() string {
	ids := make([]string, len(e.Candidates))
	for i, c := range e.Candidates {
		ids[i] = string(c.ID)
	}
	return fmt.Sprintf("%q matches %d symbols: %s", e.Name, len(ids), strings.Join(ids, ", "))
}

// ref returns node i as a Ref.
func ref(s *graph.Snapshot, i int32) Ref {
	n := s.Node(i)
	r := Ref{ID: n.ID, Kind: n.Kind, HasRow: n.HasRow}
	if n.HasRow {
		r.File, r.Line = s.File(n.File), int(n.Start)
	}
	return r
}

func refs(s *graph.Snapshot, nodes []int32) []Ref {
	out := make([]Ref, len(nodes))
	for i, n := range nodes {
		out[i] = ref(s, n)
	}
	return out
}
