package extract

import (
	"cmp"
	"go/ast"
	"go/types"
	"slices"
	"strings"

	"github.com/andyy58/compass/internal/model"
)

// usesOf records what from refers to inside the given nodes: every identifier that TypesInfo.Uses resolves to
// a symbol. Uses of symbols in the module become rows; uses of symbols outside it are only counted. Locals,
// parameters, builtins and package names are no symbol and are skipped, as are identifiers with no entry
// (broken code). Function literals are walked as part of from. A nil node is skipped, but a typed nil (a nil
// *ast.BlockStmt in an ast.Node) is not, and makes ast.Inspect panic: callers check such fields first.
func (w *walker) usesOf(from model.SymbolID, s srcFile, nodes ...ast.Node) {
	for _, n := range nodes {
		if n == nil {
			continue
		}
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				// Pre-order: the call is seen before the identifier naming its function.
				if id := callee(n.Fun); id != nil {
					w.callees[id] = true
				}
			case *ast.Ident:
				w.use(from, n, s)
			}
			return true
		})
	}
}

// use records one identifier's reference, if it names a symbol.
func (w *walker) use(from model.SymbolID, ident *ast.Ident, s srcFile) {
	obj := w.info.Uses[ident]
	to, ok := w.ids.objectID(obj)
	if !ok {
		return
	}
	if !w.inModule(to) {
		w.external++
		return
	}
	line, _ := s.lines(ident.Pos(), ident.Pos())
	w.uses = append(w.uses, model.Use{From: from, To: to, File: s.rel, Line: line, How: how(obj, w.callees[ident])})
}

// how classifies a use (docs/decisions.md, 2026-12-13 Uses). A called method is an iface_call when the method
// itself is declared in an interface. This is read from the method, not from Selections: through an embedded
// interface field (s.Get on struct{ auth.Store }) the selection's receiver is the struct, yet the call
// dispatches. It also covers a method called on a type parameter, which resolves to its constraint's method.
func how(obj types.Object, isCallee bool) model.How {
	fn, ok := obj.(*types.Func)
	if !ok || !isCallee {
		return model.HowOther // a conversion's callee is a type; a called func-typed var is a var
	}
	if recv := fn.Signature().Recv(); recv != nil && types.IsInterface(recv.Type()) {
		return model.HowIfaceCall
	}
	return model.HowCall
}

// callee returns the identifier naming the function in a call's function expression: F in F(x), a.b.F(x),
// (F)(x), F[T](x) and (*T).F(x). It returns nil when there is none, as for a function literal or a call result.
func callee(fun ast.Expr) *ast.Ident {
	for {
		switch x := fun.(type) {
		case *ast.Ident:
			return x
		case *ast.SelectorExpr:
			return x.Sel
		case *ast.ParenExpr:
			fun = x.X
		case *ast.IndexExpr:
			fun = x.X
		case *ast.IndexListExpr:
			fun = x.X
		default:
			return nil
		}
	}
}

// inModule reports whether id names a symbol of the module being indexed. The test is on the package, not
// on the module path as a prefix: a nested module (go.opentelemetry.io/otel/trace inside otel) shares the
// prefix but is a dependency.
func (w *walker) inModule(id model.SymbolID) bool {
	pkg, _, _ := strings.Cut(string(id), "#")
	return w.owns(pkg)
}

// specValue returns the value that name i of a var or const spec is set to, for its uses and body words, or
// nil. In `var a, b = f(), g()` value i belongs to name i; a single value for several names (`var a, b = f()`)
// belongs to all of them. A blank name has no symbol, so its value belongs to nobody. In broken code where the
// counts don't match (`var a, b, c = f(), g()`, `const A, B = Max`, `var a, b, c = pair()`), value i still
// goes to name i and nothing else is shared.
func (w *walker) specValue(vs *ast.ValueSpec, i int) ast.Expr {
	switch {
	case i < len(vs.Values):
		return vs.Values[i]
	case len(vs.Values) == 1 && w.hasValue(vs.Values[0], i):
		return vs.Values[0]
	}
	return nil
}

// hasValue reports whether e, an expression with several values like a call returning (a, b), has a value
// at index i.
func (w *walker) hasValue(e ast.Expr, i int) bool {
	t, ok := w.info.TypeOf(e).(*types.Tuple)
	return ok && i < t.Len()
}

// allBlank reports whether a field list entry has names and all of them are _. An embedded field has none.
func allBlank(names []*ast.Ident) bool {
	for _, n := range names {
		if n.Name != "_" {
			return false
		}
	}
	return len(names) > 0
}

// sortUses orders rows by from, file, line, to and how.
func sortUses(uses []model.Use) {
	slices.SortFunc(uses, func(a, b model.Use) int {
		return cmp.Or(
			cmp.Compare(a.From, b.From),
			cmp.Compare(a.File, b.File),
			cmp.Compare(a.Line, b.Line),
			cmp.Compare(a.To, b.To),
			cmp.Compare(a.How, b.How),
		)
	})
}
