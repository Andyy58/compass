package link

import (
	"cmp"
	"go/types"
	"slices"
	"strings"

	"github.com/andyy58/compass/internal/extract"
	"github.com/andyy58/compass/internal/load"
	"github.com/andyy58/compass/internal/model"
)

// Implements returns the global rows for the module's packages: which module types implement which module
// interfaces, and which concrete method each interface method can dispatch to. Rows are de-duplicated and
// sorted by Rel, From, To. inModule reports whether an import path is a package of the module
// (load.Result.InModule); rows with an end outside it are dropped and counted in external. Packages without
// type information are skipped. pkgs must come from one full load: types.Implements compares type identities,
// and packages typed from export data or in separate loads hold different copies of shared types, so matches
// across packages are missed (measured in decisions.md, 2026-12-11).
//
// Interfaces with no methods, constraint interfaces and generic interfaces are skipped, as are aliases
// (decisions.md, 2026-12-13 Implements and dispatch). In broken code, so are interfaces whose methods name an
// undefined type, types that embed a growing instance of themselves, and pairs whose signatures differ although
// types.Implements accepts them (docs/references/gotchas.md).
func Implements(pkgs []load.Package, inModule func(pkgPath string) bool) (rows []model.Implements, external int) {
	ifaces, concrete := collect(pkgs)
	idx := newMethodIndex(concrete)
	ids := extract.NewIDs()
	seen := map[model.Implements]bool{}
	add := func(row model.Implements) {
		if seen[row] {
			return
		}
		seen[row] = true
		if !inModule(pkgOf(row.From)) || !inModule(pkgOf(row.To)) {
			external++
			return
		}
		rows = append(rows, row)
	}
	for _, iface := range ifaces {
		it := iface.Type().Underlying().(*types.Interface)
		ifaceID, ok := ids.Of(iface)
		if !ok {
			continue
		}
		for _, t := range idx.candidates(it) {
			if !hasAll(idx.sets[t], it) {
				continue // the index found one of the interface's methods; this type lacks another
			}
			if !types.Implements(t.Type(), it) && !types.Implements(types.NewPointer(t.Type()), it) {
				continue
			}
			if !idx.signaturesMatch(t, it) {
				continue // accepted only because t embeds an undefined type (gotchas.md)
			}
			typeID, ok := ids.Of(t)
			if !ok {
				continue
			}
			add(model.Implements{Rel: model.RelImplements, From: typeID, To: ifaceID})
			for i := range it.NumMethods() {
				m := it.Method(i) // the method as declared, on an embedded interface if it came from one
				target, ok := idx.runs(t, m)
				if !ok {
					continue // the method comes from an interface T embeds: what runs is not known here
				}
				from, okFrom := ids.Of(m)
				to, okTo := ids.Of(target)
				if okFrom && okTo {
					add(model.Implements{Rel: model.RelDispatch, From: from, To: to})
				}
			}
		}
	}
	slices.SortFunc(rows, func(a, b model.Implements) int {
		return cmp.Or(cmp.Compare(a.Rel, b.Rel), cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To))
	})
	return rows, external
}

// collect returns the module's package-level interfaces worth linking and its non-interface named types, in
// package and then name order.
func collect(pkgs []load.Package) (ifaces, concrete []*types.TypeName) {
	for _, p := range pkgs {
		if p.Pkg == nil || p.Pkg.Types == nil {
			continue
		}
		scope := p.Pkg.Types.Scope()
		for _, name := range scope.Names() { // sorted
			tn, ok := scope.Lookup(name).(*types.TypeName)
			if !ok || tn.IsAlias() {
				continue // an alias would repeat its target's rows under a second name
			}
			named, ok := tn.Type().(*types.Named)
			if !ok {
				continue
			}
			switch u := named.Underlying().(type) {
			case *types.Interface:
				// Every type implements an empty interface; a constraint (~int | ~float64) is not a method set; a
				// generic interface matches nothing until instantiated (docs/tech-debt.md).
				if !u.Empty() && u.IsMethodSet() && named.TypeParams().Len() == 0 && !namesInvalid(u) {
					ifaces = append(ifaces, tn)
				}
			case *types.Basic:
				if u.Kind() != types.Invalid { // a type whose definition did not type-check has no methods
					concrete = append(concrete, tn)
				}
			default:
				if !expandsForever(named, map[*types.TypeName][]types.Type{}) {
					concrete = append(concrete, tn)
				}
			}
		}
	}
	return ifaces, concrete
}

// methodIndex groups the module's types by the methods they have, as x/tools' CHA does
// (go/callgraph/internal/chautil), so types.Implements runs only for types with every method an interface
// needs. Methods are keyed by types.Func.Id: an unexported name carries its package, so two packages' same-named
// unexported methods never match each other.
type methodIndex struct {
	byID map[string][]*types.TypeName         // method Id → types whose *T method set has it, in collect order
	sets map[*types.TypeName]*types.MethodSet // *T's method set, which holds T's methods too
}

func newMethodIndex(concrete []*types.TypeName) *methodIndex {
	idx := &methodIndex{byID: map[string][]*types.TypeName{}, sets: map[*types.TypeName]*types.MethodSet{}}
	for _, t := range concrete {
		ms := types.NewMethodSet(types.NewPointer(t.Type()))
		idx.sets[t] = ms
		for i := range ms.Len() {
			id := ms.At(i).Obj().Id()
			idx.byID[id] = append(idx.byID[id], t)
		}
	}
	return idx
}

// candidates returns the shortest list of types under one of its method Ids. The caller keeps those that have
// the rest (hasAll); types.Implements then compares signatures.
func (idx *methodIndex) candidates(it *types.Interface) []*types.TypeName {
	var shortest []*types.TypeName
	for i := range it.NumMethods() {
		list := idx.byID[it.Method(i).Id()]
		if i == 0 || len(list) < len(shortest) {
			shortest = list
		}
	}
	return shortest
}

// hasAll reports whether ms has every method of it.
func hasAll(ms *types.MethodSet, it *types.Interface) bool {
	for i := range it.NumMethods() {
		if m := it.Method(i); ms.Lookup(m.Pkg(), m.Name()) == nil { // Lookup matches by Id
			return false
		}
	}
	return true
}

// runs returns the method a call to interface method m runs on a t or *t: t's own, or one promoted from an
// embedded type. It returns false when that method is itself abstract (t embeds an interface).
func (idx *methodIndex) runs(t *types.TypeName, m *types.Func) (*types.Func, bool) {
	sel := idx.sets[t].Lookup(m.Pkg(), m.Name())
	if sel == nil {
		return nil, false
	}
	fn, ok := sel.Obj().(*types.Func)
	if !ok || types.IsInterface(fn.Signature().Recv().Type()) {
		return nil, false
	}
	return fn, true
}

// signaturesMatch reports whether every method t has for it has exactly the interface method's signature.
// types.Implements should ensure it, but accepts a mismatch when t embeds an undefined type (go/types assumes such
// a type might supply anything), so `struct{ Missing }` with `M(string)` would implement `M(int)`.
func (idx *methodIndex) signaturesMatch(t *types.TypeName, it *types.Interface) bool {
	for i := range it.NumMethods() {
		m := it.Method(i)
		sel := idx.sets[t].Lookup(m.Pkg(), m.Name())
		if sel == nil || !types.Identical(sel.Type(), m.Type()) { // receivers are not compared
			return false
		}
	}
	return true
}

// namesInvalid reports whether a method of it, embedded ones included, mentions a type that did not resolve.
// go/types gives every undefined type the same invalid type, so `M(MissingA)` would match `M(MissingB)`. Only an
// invalid type is identical to an invalid type, so an interface free of them cannot be matched this way. Each
// method is checked on its own: the interface's own string names an embedded interface without its methods.
// TypeString writes the type as "invalid type", which no real type name can be (it has a space); a named type
// whose definition failed prints by name, but two such types are distinct, so they cannot match either.
func namesInvalid(it *types.Interface) bool {
	for i := range it.NumMethods() {
		if strings.Contains(types.TypeString(it.Method(i).Type(), nil), "invalid type") {
			return true
		}
	}
	return false
}

// maxInstances is how many different instances of one generic type an embedding chain may hold before
// expandsForever calls it endless. Real chains close after one or two (Node[T] embedding *Node[T] or *Node[int]).
const maxInstances = 8

// expandsForever reports whether t's embedded fields keep reaching new instances of a generic type, as in
// `type Node[T any] struct{ *Node[[]T] }`: types.NewMethodSet never returns on such a type, and go/types does not
// always report it as an error. path holds, per generic type, the instances on the current chain. A chain that
// reaches an instance already on it closes and is fine (`type L struct{ *L }`, `Node[T]` embedding `*Node[T]`);
// one that holds maxInstances different instances is taken to be endless. Unnamed structs, reached through an
// alias, are walked too.
func expandsForever(t types.Type, path map[*types.TypeName][]types.Type) bool {
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok {
		t = types.Unalias(p.Elem())
	}
	var st *types.Struct
	switch t := t.(type) {
	case *types.Struct:
		st = t
	case *types.Named:
		origin := t.Origin().Obj()
		for _, prev := range path[origin] {
			if types.Identical(prev, t) {
				return false
			}
		}
		if len(path[origin]) >= maxInstances {
			return true
		}
		s, ok := t.Underlying().(*types.Struct)
		if !ok {
			return false
		}
		st = s
		path[origin] = append(path[origin], t)
		defer func() { path[origin] = path[origin][:len(path[origin])-1] }()
	default:
		return false
	}
	for i := range st.NumFields() {
		if f := st.Field(i); f.Embedded() && expandsForever(f.Type(), path) {
			return true
		}
	}
	return false
}

// pkgOf returns the package part of an ID: example.com/shop/auth#Store.Get → example.com/shop/auth.
func pkgOf(id model.SymbolID) string {
	pkg, _, _ := strings.Cut(string(id), "#")
	return pkg
}
