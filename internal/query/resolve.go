package query

import (
	"slices"
	"strings"

	"github.com/andyy58/compass/internal/graph"
	"github.com/andyy58/compass/internal/model"
)

// Resolve finds the symbol a typed name means. It tries five tiers, most specific first, and the first tier with
// any match decides: one match is the answer, several are an *AmbiguousError listing them. It never falls
// through to a vaguer tier to find a unique match. Matching is exact and case-sensitive, and only symbols with a
// row are named.
//
//  1. the full ID:                  example.com/shop/auth#Store.Get
//  2. the ID without the module:    auth#Store.Get
//  3. package name, then the rest:  auth.Store.Get
//  4. the part after '#':           Store.Get
//  5. the last name:                Get
func Resolve(s *graph.Snapshot, name string) (model.SymbolID, error) {
	for _, tier := range []func(*graph.Snapshot, string) []int32{byFullID, byModuleRelative, byPackageName,
		(*graph.Snapshot).ByQualified, (*graph.Snapshot).ByName} {
		matches := tier(s, name)
		switch len(matches) {
		case 0:
			continue
		case 1:
			return s.Node(matches[0]).ID, nil
		}
		return "", &AmbiguousError{Name: name, Candidates: refs(s, matches)}
	}
	return "", &NotFoundError{Name: name}
}

func byFullID(s *graph.Snapshot, name string) []int32 {
	if i, ok := s.Lookup(model.SymbolID(name)); ok && s.Node(i).HasRow {
		return []int32{i}
	}
	return nil
}

// byModuleRelative reads name as an ID without the module path: "auth#Store.Get", or "#Main" for the module's
// root package.
func byModuleRelative(s *graph.Snapshot, name string) []int32 {
	if !strings.Contains(name, "#") {
		return nil
	}
	if !strings.HasPrefix(name, "#") {
		name = "/" + name
	}
	return byFullID(s, s.Module+name)
}

// byPackageName reads name as "<package name>.<rest>": every package of that name is tried, so two packages
// named store give two candidates.
func byPackageName(s *graph.Snapshot, name string) []int32 {
	pkg, rest, ok := strings.Cut(name, ".")
	if !ok || strings.Contains(name, "#") {
		return nil
	}
	var out []int32
	for _, path := range s.PackagesNamed(pkg) {
		out = append(out, byFullID(s, path+"#"+rest)...)
	}
	slices.Sort(out) // nodes with a row are numbered in ID order
	return out
}
