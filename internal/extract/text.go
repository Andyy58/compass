package extract

import (
	"crypto/sha256"
	"encoding/hex"
	"go/ast"
	"go/token"
	"strings"

	"github.com/andyy58/compass/internal/load"
)

// srcFile is one syntax file with the bytes it was parsed from, so a node's text can be cut out by position.
type srcFile struct {
	tf   *token.File // nil if the file is unknown to the file set
	rel  string      // path relative to the repo root
	text []byte      // nil if load did not capture it: text and hashes are then of empty input
}

func newSrcFile(fset *token.FileSet, f *ast.File, src load.Source) srcFile {
	return srcFile{tf: fset.File(f.Pos()), rel: src.File, text: src.Text}
}

// slice returns the source bytes from from up to (not including) to, or nil if they are not available.
func (s srcFile) slice(from, to token.Pos) []byte {
	if s.tf == nil || s.text == nil || !from.IsValid() || !to.IsValid() {
		return nil
	}
	a, b := s.tf.Offset(from), s.tf.Offset(to)
	if a < 0 || b > len(s.text) || a > b || s.tf.Size() != len(s.text) {
		return nil
	}
	return s.text[a:b]
}

// code returns the source from from to to with all whitespace runs collapsed to single spaces.
func (s srcFile) code(from, to token.Pos) string {
	return strings.Join(strings.Fields(string(s.slice(from, to))), " ")
}

// nodeCode returns a node's source, whitespace collapsed.
func (s srcFile) nodeCode(n ast.Node) string { return s.code(n.Pos(), n.End()) }

// lines returns the first and last line of the range from from to to.
func (s srcFile) lines(from, to token.Pos) (int, int) {
	if s.tf == nil {
		return 0, 0
	}
	return s.tf.Line(from), s.tf.Line(to)
}

// hash returns the first 16 hex characters of the SHA-256 of the source from from to to
// (docs/plans/m1-step-2-symbols.md, decision 3).
func (s srcFile) hash(from, to token.Pos) string {
	sum := sha256.Sum256(s.slice(from, to))
	return hex.EncodeToString(sum[:])[:16]
}

// docText returns the text of the given comment groups, each with trailing whitespace trimmed, joined by
// newlines; nil and empty groups are skipped.
func docText(groups ...*ast.CommentGroup) string {
	var parts []string
	for _, g := range groups {
		if t := strings.TrimRight(g.Text(), " \t\r\n"); t != "" { // Text is nil-safe
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n")
}

// startWithDoc returns where a node's hashed source begins: its doc comment if it has one, else start.
func startWithDoc(doc *ast.CommentGroup, start token.Pos) token.Pos {
	if doc != nil && doc.Pos() < start {
		return doc.Pos()
	}
	return start
}

// specDoc returns a type, var or const spec's doc comment: its own, else its declaration's when the
// declaration holds this one spec only (decision 2).
func specDoc(d *ast.GenDecl, own *ast.CommentGroup) *ast.CommentGroup {
	if own == nil && len(d.Specs) == 1 {
		return d.Doc
	}
	return own
}

// specStart returns where a spec's own source begins: at the keyword when the declaration is ungrouped
// (`type X struct{...}`), else at the spec.
func specStart(d *ast.GenDecl, spec ast.Spec) token.Pos {
	if !d.Lparen.IsValid() {
		return d.Pos()
	}
	return spec.Pos()
}

// embeddedName returns the identifier naming an embedded field: T in T, *T, pkg.T, T[X] and *pkg.T[X].
// go/types keys the field's entry in Defs by this identifier.
func embeddedName(e ast.Expr) *ast.Ident {
	for {
		switch x := e.(type) {
		case *ast.Ident:
			return x
		case *ast.StarExpr:
			e = x.X
		case *ast.ParenExpr:
			e = x.X
		case *ast.SelectorExpr:
			e = x.Sel
		case *ast.IndexExpr:
			e = x.X
		case *ast.IndexListExpr:
			e = x.X
		default:
			return nil
		}
	}
}
