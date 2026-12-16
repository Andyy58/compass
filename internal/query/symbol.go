package query

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"

	"github.com/andyy58/compass/internal/graph"
	"github.com/andyy58/compass/internal/model"
	"github.com/andyy58/compass/internal/store"
)

// Symbol returns, for a full ID with a row (*NotFoundError otherwise), id's full row (signature and doc are read from the index, which the Snapshot does not hold),
// its members, and its source lines read from disk now. A file that is gone, unreadable or shorter than the
// declaration gives no source and a Note, not an error: source is not stored (design.md § The data).
func Symbol(s *graph.Snapshot, id model.SymbolID) (SymbolInfo, error) {
	x, ok := s.Lookup(id)
	if !ok || !s.Node(x).HasRow {
		return SymbolInfo{}, &NotFoundError{Name: string(id)}
	}
	row, ok, err := store.ReadSymbol(s.IndexPath, id)
	if err != nil {
		return SymbolInfo{}, err
	}
	if !ok {
		return SymbolInfo{}, fmt.Errorf("%s is in the snapshot but not in %s: the index changed; reload", id,
			s.IndexPath)
	}
	info := SymbolInfo{Symbol: row, Members: refs(s, members(s, x))}
	info.Source, info.Note = source(filepath.Join(s.Root, filepath.FromSlash(row.File)), row.StartLine, row.EndLine)
	return info, nil
}

// members returns the nodes whose parent is x. Their IDs extend x's ("pkg#T" → "pkg#T.M") and nodes with a row
// are in ID order, so they sit in one run right after x.
func members(s *graph.Snapshot, x int32) []int32 {
	var out []int32
	for i := x + 1; int(i) < s.Rows(); i++ {
		n := s.Node(i)
		if len(n.ID) <= len(s.Node(x).ID) || n.ID[:len(s.Node(x).ID)] != s.Node(x).ID {
			break
		}
		if n.Parent == x {
			out = append(out, i)
		}
	}
	return out
}

// source reads lines start..end of path. It returns nil and a note when it cannot read all of them: a shorter
// file has changed since indexing, so its lines may not be this declaration.
func source(path string, start, end int) ([]string, string) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Sprintf("source not shown: %v", err)
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for n := 1; n <= end && sc.Scan(); n++ {
		if n >= start {
			lines = append(lines, sc.Text())
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Sprintf("source not shown: %v", err)
	}
	if len(lines) < end-start+1 {
		// The file changed since it was indexed: the lines there may not be this declaration at all.
		return nil, fmt.Sprintf("source not shown: the file has changed since it was indexed (%d of %d lines)",
			len(lines), end-start+1)
	}
	return lines, ""
}

// Implementations answers, for a full ID with a row (*NotFoundError otherwise), by id's kind: an interface gives the types implementing it; a struct or other named
// type, the interfaces it implements; an interface method, the methods its calls dispatch to; a method, the
// interface methods that dispatch to it.
func Implementations(s *graph.Snapshot, id model.SymbolID) (Impls, error) {
	x, ok := s.Lookup(id)
	if !ok || !s.Node(x).HasRow {
		return Impls{}, &NotFoundError{Name: string(id)}
	}
	out := Impls{Of: ref(s, x)}
	var items []int32
	switch k := s.Node(x).Kind; k {
	case model.KindInterface:
		out.Relation, items = "implemented by", s.ImplementedBy(x)
	case model.KindStruct, model.KindType:
		out.Relation, items = "implements", s.Implements(x)
	case model.KindIfaceMethod:
		out.Relation, items = "dispatches to", s.DispatchesTo(x)
	case model.KindMethod:
		out.Relation, items = "dispatched from", s.DispatchedFrom(x)
	default:
		return Impls{}, fmt.Errorf("%s is a %s: implementations are for types, interfaces and methods; try symbol",
			id, k)
	}
	out.Items = refs(s, items) // the Snapshot keeps each relation sorted by ID
	return out, nil
}
