package extract

import (
	"cmp"
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// splitWords splits text into lowercase words: first on anything that is not a letter or digit, then each
// piece on case changes, with digits kept on the word before them (docs/design.md § Search documents):
//
//	HandleLogin → handle login     HTTPServer → http server     userID → user id
//	sha256Sum   → sha256 sum       user_id    → user id         "not found: %s" → not found s
//
// It drops nothing; callers filter. Step 7 uses it for name words too.
func splitWords(text string) []string {
	var out []string
	pieces := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for _, piece := range pieces {
		rs := []rune(piece)
		start := 0
		for i := 1; i < len(rs); i++ {
			if wordStart(rs, i) {
				out = append(out, strings.ToLower(string(rs[start:i])))
				start = i
			}
		}
		out = append(out, strings.ToLower(string(rs[start:])))
	}
	return out
}

// wordStart reports whether a new word starts at rs[i]: an upper-case letter after a lower-case letter or a
// digit (userID, sha256Sum), or the last capital of an acronym followed by lower case (HTTPServer → Server).
// A lone s after an acronym is its plural, not a word: IDs → ids, URLsByHost → urls by host.
func wordStart(rs []rune, i int) bool {
	if !unicode.IsUpper(rs[i]) {
		return false
	}
	prev := rs[i-1]
	if unicode.IsLower(prev) || unicode.IsDigit(prev) {
		return true
	}
	if !unicode.IsUpper(prev) || i+1 >= len(rs) || !unicode.IsLower(rs[i+1]) {
		return false
	}
	plural := rs[i+1] == 's' && (i+2 == len(rs) || !unicode.IsLower(rs[i+2]))
	return !plural
}

// bodyNoise holds words too common in Go bodies to help a search.
var bodyNoise = map[string]bool{"err": true, "nil": true, "true": true, "false": true}

// keepBodyWord reports whether a split word belongs in body words: not noise, not a single letter, not only
// digits.
func keepBodyWord(word string) bool {
	if bodyNoise[word] || len([]rune(word)) < 2 {
		return false
	}
	return strings.ContainsFunc(word, unicode.IsLetter) // splitWords leaves only letters and digits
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
	var words []string
	for _, p := range pieces {
		for _, word := range splitWords(p.text) {
			if keepBodyWord(word) {
				words = append(words, word)
			}
		}
	}
	return strings.Join(words, " ")
}
