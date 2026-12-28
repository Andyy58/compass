package extract

import (
	"cmp"
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/andyy58/compass/internal/words"
)

// bodyNoise holds words too common in Go bodies to help a search.
var bodyNoise = map[string]bool{"err": true, "nil": true, "true": true, "false": true}

// keepBodyWord reports whether a split word belongs in body words: not noise, not a single letter, not only
// digits.
func keepBodyWord(word string) bool {
	if bodyNoise[word] || len([]rune(word)) < 2 {
		return false
	}
	return strings.ContainsFunc(word, unicode.IsLetter) // words.Split leaves only letters and digits
}

// bodyWords returns the words of a body, space-joined in source order with repeats kept: every identifier
// (resolved or not, locals included), every string literal and every comment inside node. node must not be
// nil or a typed nil.
func bodyWords(node ast.Node, s srcFile) string {
	type piece struct {
		pos  token.Pos
		text string
	}
	var pieces []piece
	ast.Inspect(node, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			pieces = append(pieces, piece{n.Pos(), n.Name})
		case *ast.BasicLit:
			if n.Kind == token.STRING {
				text, err := strconv.Unquote(n.Value)
				if err != nil {
					text = n.Value // malformed in broken code: its letters still count
				}
				pieces = append(pieces, piece{n.Pos(), text})
			}
		}
		return true
	})
	for _, g := range s.comments { // the file's comments, which the syntax tree keeps apart from the nodes
		for _, c := range g.List {
			if c.Pos() >= node.Pos() && c.End() <= node.End() {
				pieces = append(pieces, piece{c.Pos(), c.Text})
			}
		}
	}
	slices.SortStableFunc(pieces, func(a, b piece) int { return cmp.Compare(a.pos, b.pos) })
	var out []string
	for _, p := range pieces {
		for _, word := range words.Split(p.text) {
			if keepBodyWord(word) {
				out = append(out, word)
			}
		}
	}
	return strings.Join(out, " ")
}
