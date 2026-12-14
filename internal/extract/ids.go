package extract

import (
	"go/types"
	"strconv"

	"github.com/andyy58/compass/internal/model"
)

// IDs turns analyzer objects into symbol IDs (docs/design.md § Symbols). It works from the object alone, so it
// handles objects of the package being extracted and objects of other packages reached through Uses, including
// those read from export data. It does not know the module: callers drop IDs outside it. It is exported for
// link, whose rows must carry exactly the IDs extract gave the same objects.
//
// Make one with NewIDs (the zero value is not usable). One IDs serves one extract call or one link pass; it is not
// safe for concurrent use.
type IDs struct {
	// fieldOwners caches, per package, which package-level named struct declares each field.
	fieldOwners map[*types.Package]map[*types.Var]*types.TypeName
}

// NewIDs returns an empty IDs.
func NewIDs() *IDs {
	return &IDs{fieldOwners: map[*types.Package]map[*types.Var]*types.TypeName{}}
}

// Of returns obj's symbol ID, or false if obj is not a symbol: a local, parameter, receiver, result,
// type parameter, blank name, package name, label, or anything of the universe (error, len, nil, error.Error),
// which has no package. It is also false for an init function, which is a symbol but whose ID needs its file and
// its place among that file's inits, which the object does not carry: extract builds it with initID.
func (r *IDs) Of(obj types.Object) (model.SymbolID, bool) {
	if obj == nil || obj.Pkg() == nil || obj.Name() == "_" {
		return "", false
	}
	switch obj := obj.(type) {
	case *types.Func:
		return funcID(obj)
	case *types.Var:
		if obj.IsField() {
			return r.fieldID(obj)
		}
		return packageLevelID(obj)
	case *types.Const, *types.TypeName: // TypeName covers aliases too
		return packageLevelID(obj)
	}
	return "", false // *types.PkgName, *types.Label, *types.Builtin, *types.Nil
}

// packageLevelID gives <pkgpath>#<Name> for an object declared in its package's scope, and false for one
// declared anywhere inside (a local, parameter, result or type parameter).
func packageLevelID(obj types.Object) (model.SymbolID, bool) {
	if obj.Parent() != obj.Pkg().Scope() {
		return "", false
	}
	return symbolID(obj.Pkg(), obj.Name()), true
}

// funcID gives the ID of a function, a method or an interface method.
func funcID(fn *types.Func) (model.SymbolID, bool) {
	// A method of an instantiated type (List[int].Push) is a copy; its origin is the method as declared.
	fn = fn.Origin()
	recv := fn.Signature().Recv()
	if recv == nil {
		// go/types gives an init function the package scope as parent although it is not declared there.
		// Its ID needs its file and position among that file's inits, which the object does not carry: see initID.
		if fn.Name() == "init" {
			return "", false
		}
		return packageLevelID(fn)
	}
	// A concrete method's receiver is T or *T, where T is a package-level named type, possibly generic.
	// An abstract method's receiver is its interface: a *Named when the interface was declared as a named
	// type, an *Interface for an interface literal, which has no ID. The named type's package is the one that
	// declared the method, which matters when the method is reached through an embedding interface.
	t := types.Unalias(recv.Type())
	if p, ok := t.(*types.Pointer); ok {
		t = types.Unalias(p.Elem())
	}
	named, ok := t.(*types.Named)
	if !ok {
		return "", false
	}
	owner := named.Origin().Obj() // type parameters dropped: List[T] → List
	if owner.Pkg() == nil || owner.Parent() != owner.Pkg().Scope() {
		return "", false // a local interface type's methods are not symbols
	}
	if !declaredOn(named.Origin(), fn) {
		return "", false // a duplicate declaration, which go/types did not attach to the type
	}
	return symbolID(owner.Pkg(), owner.Name()+"."+fn.Name()), true
}

// fieldID gives <pkgpath>#<Type>.<Field> for a field in the own field list of a package-level named struct.
// Fields of anonymous structs, of structs nested inside a field's type and of local types have no ID.
func (r *IDs) fieldID(field *types.Var) (model.SymbolID, bool) {
	// A field of an instantiated struct (List[int].head) is a copy; its origin is the field as declared.
	field = field.Origin()
	owners, ok := r.fieldOwners[field.Pkg()]
	if !ok {
		owners = structFieldOwners(field.Pkg().Scope())
		r.fieldOwners[field.Pkg()] = owners
	}
	owner, ok := owners[field]
	if !ok {
		return "", false
	}
	return symbolID(owner.Pkg(), owner.Name()+"."+field.Name()), true
}

// structFieldOwners maps each field of a package-level named struct to the type that declares it. A field
// knows its package but not its struct, so the scope is scanned once and the result cached.
//
// `type B A` shares A's underlying struct, so A's fields appear under both. The declaring type is the one
// whose name comes last at or before the field: A's fields follow A's name in A's file, and B is either in
// another file (a disjoint position range) or elsewhere in this one. Export data keeps lines, so this holds
// for imported packages too.
func structFieldOwners(scope *types.Scope) map[*types.Var]*types.TypeName {
	owners := map[*types.Var]*types.TypeName{}
	for _, name := range scope.Names() { // sorted, so ties resolve the same way every time
		tn, ok := scope.Lookup(name).(*types.TypeName)
		if !ok || tn.IsAlias() {
			continue // an alias declares no fields of its own
		}
		st, ok := tn.Type().Underlying().(*types.Struct)
		if !ok {
			continue
		}
		for i := range st.NumFields() {
			f := st.Field(i)
			if f.Origin() != f {
				continue // `type IntList List[int]`: an instantiated copy; List declares the field
			}
			if prev, seen := owners[f]; seen && !closerBefore(tn, prev, f) {
				continue
			}
			owners[f] = tn
		}
	}
	return owners
}

// closerBefore reports whether a is declared at or before f and later than b.
func closerBefore(a, b *types.TypeName, f *types.Var) bool {
	return a.Pos() <= f.Pos() && (b.Pos() > f.Pos() || a.Pos() > b.Pos())
}

// initID gives the ID of the n-th init function (counting from 1) in relFile, a path relative to the repo
// root: <pkgpath>#init@<relFile>, then #<n> for the second and later. These IDs may shift when an init is
// added above; that is safe because nothing can refer to an init (docs/design.md § Symbols).
func initID(pkgPath, relFile string, n int) model.SymbolID {
	id := pkgPath + "#init@" + relFile
	if n > 1 {
		id += "#" + strconv.Itoa(n)
	}
	return model.SymbolID(id)
}

// symbolID joins a package path and a name within it.
func symbolID(pkg *types.Package, name string) model.SymbolID {
	return model.SymbolID(pkg.Path() + "#" + name)
}

// declaredOn reports whether fn is one of named's own methods: for an interface, one written in it; otherwise
// a method declared with named as receiver. A method declared twice is attached once; the copy is not.
func declaredOn(named *types.Named, fn *types.Func) bool {
	if iface, ok := named.Underlying().(*types.Interface); ok {
		for i := range iface.NumExplicitMethods() {
			if iface.ExplicitMethod(i) == fn {
				return true
			}
		}
		return false
	}
	for i := range named.NumMethods() {
		if named.Method(i) == fn {
			return true
		}
	}
	return false
}
