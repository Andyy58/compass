package extract

import (
	"go/ast"
	"go/types"
	"slices"
	"strings"

	"github.com/andyy58/compass/internal/load"
	"github.com/andyy58/compass/internal/model"
)

// Package returns p's facts: one symbol row for every top-level function, method, type, var and const of
// the module, every field of its named structs and every method written in its named interfaces, sorted by
// ID; each symbol's uses of other symbols of the module (see usesOf); and their search documents (searchDocs).
// inModule reports whether an import path is a package of the module (load.Result.InModule); uses of symbols
// in packages it rejects are counted, not kept. A package with no type information gives no rows.
func Package(p load.Package, inModule func(pkgPath string) bool) model.PackageFacts {
	facts := model.PackageFacts{Package: p.Path}
	if p.Pkg == nil || p.Pkg.TypesInfo == nil {
		return facts
	}
	w := &walker{pkg: p, owns: inModule, info: p.Pkg.TypesInfo, ids: NewIDs(), seen: map[model.SymbolID]bool{},
		callees: map[*ast.Ident]bool{}}
	for i, f := range p.Pkg.Syntax {
		var src load.Source
		if i < len(p.Sources) {
			src = p.Sources[i]
		}
		w.file(f, newSrcFile(p.Pkg.Fset, f, src))
	}
	slices.SortFunc(w.rows, func(a, b model.Symbol) int { return strings.Compare(string(a.ID), string(b.ID)) })
	sortUses(w.uses)
	facts.Symbols, facts.Uses, facts.ExternalUses = w.rows, w.uses, w.external
	facts.Docs = searchDocs(p.Dir, w.rows)
	return facts
}

// walker collects one package's symbol and use rows.
type walker struct {
	pkg      load.Package
	owns     func(pkgPath string) bool // whether an import path is a package of the module
	info     *types.Info
	ids      *IDs
	rows     []model.Symbol
	seen     map[model.SymbolID]bool // IDs already in rows
	uses     []model.Use
	external int                 // uses of symbols outside the module
	callees  map[*ast.Ident]bool // identifiers naming the function of a call, found while walking for uses
}

// file walks f's top-level declarations.
func (w *walker) file(f *ast.File, s srcFile) {
	inits := 0
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil && d.Name.Name == "init" {
				inits++
				w.funcDecl(d, s, initID(w.pkg.Path, s.rel, inits), true)
				continue
			}
			id, ok := w.ids.Of(w.info.Defs[d.Name])
			w.funcDecl(d, s, id, ok)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch spec := spec.(type) {
				case *ast.TypeSpec:
					w.typeSpec(d, spec, s)
				case *ast.ValueSpec:
					w.valueSpec(d, spec, s)
				}
			}
		}
	}
}

// add appends a row, filling in its package and file, unless its ID did not resolve, is outside the module or
// is already taken. It reports whether the row was added: only then are the symbol's uses recorded.
//
// An ID is taken twice only in code that does not compile: a field and a method of one name (common while a
// field becomes a getter), or an interface method written twice. The first declaration in file order keeps
// the ID; the store's symbols table has one row per ID.
func (w *walker) add(row model.Symbol, ok bool, s srcFile) bool {
	if !ok || !w.inModule(row.ID) || w.seen[row.ID] {
		return false
	}
	w.seen[row.ID] = true
	row.Pkg, row.File = w.pkg.Path, s.rel
	w.rows = append(w.rows, row)
	return true
}

func (w *walker) funcDecl(d *ast.FuncDecl, s srcFile, id model.SymbolID, ok bool) {
	row := model.Symbol{ID: id, Kind: model.KindFunc, Name: d.Name.Name}
	if d.Recv != nil {
		row.Kind, row.Parent = model.KindMethod, methodParent(id)
	}
	row.StartLine, row.EndLine = s.lines(d.Pos(), d.End())
	row.Signature = s.code(d.Pos(), d.Type.End())
	row.Doc = docText(d.Doc)
	row.Hash = s.hash(startWithDoc(d.Doc, d.Pos()), d.End())
	if d.Body != nil { // nil for a function written in assembly
		row.BodyWords = bodyWords(d.Body, s)
	}
	if !w.add(row, ok, s) {
		return
	}
	// The signature and the body; the receiver is left out, or every method would use its own type.
	w.usesOf(id, s, d.Type)
	if d.Body != nil { // nil for a function written in assembly
		w.usesOf(id, s, d.Body)
	}
}

// methodParent strips the method name off a method's ID: pkg#T.M → pkg#T.
func methodParent(id model.SymbolID) model.SymbolID {
	hash := strings.LastIndex(string(id), "#")
	dot := strings.LastIndex(string(id), ".")
	if hash < 0 || dot < hash { // hash < 0: the ID did not resolve, e.g. a method on an undefined type
		return ""
	}
	return id[:dot]
}

func (w *walker) typeSpec(d *ast.GenDecl, ts *ast.TypeSpec, s srcFile) {
	id, ok := w.ids.Of(w.info.Defs[ts.Name])
	if !ok {
		return
	}
	start, doc := specStart(d, ts), specDoc(d, ts.Doc)
	row := model.Symbol{ID: id, Kind: model.KindType, Name: ts.Name.Name, Doc: docText(doc)}
	row.StartLine, row.EndLine = s.lines(start, ts.End())
	row.Hash = s.hash(startWithDoc(doc, start), ts.End())
	row.Signature = "type " + s.nodeCode(ts)
	alias := ts.Assign.IsValid()
	if !alias {
		header := "type " + ts.Name.Name
		if ts.TypeParams != nil {
			header += s.code(ts.TypeParams.Opening, ts.TypeParams.Closing+1)
		}
		switch w.info.Defs[ts.Name].Type().Underlying().(type) {
		case *types.Struct:
			row.Kind = model.KindStruct
		case *types.Interface:
			row.Kind = model.KindInterface
		}
		switch ast.Unparen(ts.Type).(type) {
		case *ast.StructType:
			row.Signature = header + " struct"
		case *ast.InterfaceType:
			row.Signature = header + " interface"
		}
	}
	if !w.add(row, true, s) {
		return
	}
	if ts.TypeParams != nil {
		w.usesOf(id, s, ts.TypeParams) // the constraints
	}
	if alias { // an alias declares no fields or methods of its own; what it names, it uses
		w.usesOf(id, s, ts.Type)
		return
	}
	switch t := ast.Unparen(ts.Type).(type) {
	case *ast.StructType:
		for _, f := range t.Fields.List {
			w.field(id, f, s)
		}
	case *ast.InterfaceType:
		for _, f := range t.Methods.List {
			w.ifaceMethod(id, f, s)
		}
	default:
		w.usesOf(id, s, ts.Type)
	}
}

// member starts the row for a field or interface method f of parent: lines, doc (with the line comment)
// and hash (doc, the field and its line comment).
func member(parent model.SymbolID, kind model.Kind, f *ast.Field, s srcFile) model.Symbol {
	row := model.Symbol{Kind: kind, Parent: parent, Doc: docText(f.Doc, f.Comment)}
	row.StartLine, row.EndLine = s.lines(f.Pos(), f.End())
	end := f.End()
	if f.Comment != nil && f.Comment.End() > end {
		end = f.Comment.End()
	}
	row.Hash = s.hash(startWithDoc(f.Doc, f.Pos()), end)
	return row
}

// field adds one row per name f declares in a struct, with its uses; an embedded field is named by its type.
// A blank field (`_ noCopy`) has no row, so its type's uses belong to the struct.
func (w *walker) field(parent model.SymbolID, f *ast.Field, s srcFile) {
	if allBlank(f.Names) {
		w.usesOf(parent, s, f.Type)
		return
	}
	typ := s.nodeCode(f.Type)
	if f.Tag != nil {
		typ += " " + f.Tag.Value
	}
	names, embedded := f.Names, len(f.Names) == 0
	if embedded {
		if n := embeddedName(f.Type); n != nil {
			names = []*ast.Ident{n}
		}
	}
	for _, name := range names {
		row := member(parent, model.KindField, f, s)
		id, ok := w.ids.Of(w.info.Defs[name])
		row.ID, row.Name, row.Signature = id, name.Name, name.Name+" "+typ
		if embedded {
			row.Signature = typ
		}
		if w.add(row, ok, s) {
			w.usesOf(id, s, f.Type)
		}
	}
}

// ifaceMethod adds a row for a method written in an interface; embedded interfaces and type-set terms
// have no name and are skipped.
func (w *walker) ifaceMethod(parent model.SymbolID, f *ast.Field, s srcFile) {
	if len(f.Names) == 0 { // an embedded interface or type term: no row, so its uses belong to the interface
		w.usesOf(parent, s, f.Type)
		return
	}
	ft, isFunc := f.Type.(*ast.FuncType)
	if !isFunc {
		return
	}
	name := f.Names[0]
	row := member(parent, model.KindIfaceMethod, f, s)
	id, ok := w.ids.Of(w.info.Defs[name])
	row.ID, row.Name, row.Signature = id, name.Name, name.Name+s.nodeCode(ft)
	if w.add(row, ok, s) {
		w.usesOf(id, s, ft)
	}
}

// valueSpec adds one row per non-blank name of a var or const spec. Its doc also takes the spec's line
// comment, as a field's does. The signature's type (and a const's value) come from go/types, since the source
// may leave them implicit (iota, untyped constants).
func (w *walker) valueSpec(d *ast.GenDecl, vs *ast.ValueSpec, s srcFile) {
	start, doc := specStart(d, vs), specDoc(d, vs.Doc)
	end := vs.End()
	if vs.Comment != nil && vs.Comment.End() > end {
		end = vs.Comment.End()
	}
	qual := byName(w.pkg.Pkg.Types)
	for i, name := range vs.Names {
		obj := w.info.Defs[name]
		id, ok := w.ids.Of(obj) // false for _
		if !ok {
			continue
		}
		row := model.Symbol{ID: id, Name: name.Name, Doc: docText(doc, vs.Comment)}
		row.StartLine, row.EndLine = s.lines(start, vs.End())
		row.Hash = s.hash(startWithDoc(doc, start), end)
		switch obj := obj.(type) {
		case *types.Var:
			row.Kind = model.KindVar
			row.Signature = "var " + name.Name + " " + types.TypeString(obj.Type(), qual)
		case *types.Const:
			row.Kind = model.KindConst
			row.Signature = "const " + name.Name + " " + types.TypeString(obj.Type(), qual) + " = " +
				constText(obj.Val())
		}
		value := w.specValue(vs, i)
		if value != nil {
			row.BodyWords = bodyWords(value, s)
		}
		if w.add(row, true, s) {
			w.usesOf(id, s, vs.Type, value) // its type, and the value it is set to
		}
	}
}
