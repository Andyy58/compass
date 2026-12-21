package query

import (
	"bytes"
	"fmt"

	"github.com/andyy58/compass/internal/graph"
	"github.com/andyy58/compass/internal/model"
	"github.com/andyy58/compass/internal/store"
)

// Symbol returns the indexed row and members for a full ID (*NotFoundError without a row).
// When the file has changed or source cannot be read, Note explains why source is omitted.
func Symbol(s *graph.Snapshot, id model.SymbolID) (SymbolInfo, error) {
	x, ok := s.Lookup(id)
	if !ok || !s.Node(x).HasRow {
		return SymbolInfo{}, &NotFoundError{Name: string(id)}
	}
	r, err := store.OpenReader(s.IndexPath)
	if err != nil {
		return SymbolInfo{}, err
	}
	row, ok, err := r.ReadSymbol(id)
	if err != nil {
		r.Close()
		return SymbolInfo{}, err
	}
	if !ok {
		r.Close()
		return SymbolInfo{}, fmt.Errorf("%s is in the snapshot but not in %s: the index changed; reload", id,
			s.IndexPath)
	}
	files, err := r.ReadFiles([]string{row.File})
	r.Close()
	if err != nil {
		return SymbolInfo{}, err
	}
	f := checkFile(s.Root, files[row.File], true)
	info := SymbolInfo{Symbol: row, Members: refs(s, members(s, x)), Stale: f.note != "", Note: f.note}
	if !info.Stale {
		info.Source, info.Note = source(f.data, row.StartLine, row.EndLine)
	}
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

// source returns the inclusive, one-based line range from the verified bytes.
// Copy only the selected lines so the result does not retain the entire file.
func source(data []byte, start, end int) ([]string, string) {
	var lines []string
	n := 0
	for line := range bytes.Lines(data) {
		n++
		if n >= start {
			line = bytes.TrimSuffix(line, []byte("\n"))
			lines = append(lines, string(bytes.TrimSuffix(line, []byte("\r"))))
		}
		if n == end {
			return lines, ""
		}
	}
	return nil, "source not shown: indexed lines outside file"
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
