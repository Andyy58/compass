package render

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/andyy58/compass/internal/model"
	"github.com/andyy58/compass/internal/query"
)

// Calls writes callers or callees of c.Of (what is "callers" or "callees", the heading's first word): one line per hit, a deeper hit indented under the
// hit it was reached from, then "… N more" (or "… N+ more" when there are known to be more) if the cap cut any.
// IDs are shown without module.
func Calls(w io.Writer, module, what string, c query.Calls) error {
	b := &strings.Builder{}
	fmt.Fprintf(b, "%s of %s\n", what, head(module, c.Of))
	if len(c.Hits) == 0 {
		b.WriteString("  none\n")
	}
	rows := make([]row, 0, len(c.Hits))
	var add func(i int, parent []model.SymbolID)
	children := tree(c.Hits)
	add = func(i int, parent []model.SymbolID) {
		h := c.Hits[i]
		notes := callNotes(module, h)
		// Under an interface call, the path also holds the dispatch target the hit was reached through: name it,
		// or two implementations' callees would look alike.
		if len(h.Path) > len(parent) {
			notes += "  in " + short(module, h.Path[len(parent)])
		}
		rows = append(rows, row{indent: 2 * h.Depth, id: short(module, h.ID), rest: notes})
		for _, j := range children[i] {
			add(j, append(slices.Clip(h.Path), h.ID))
		}
	}
	for i, h := range c.Hits {
		if h.Depth == 1 {
			add(i, nil)
		}
	}
	writeRows(b, rows)
	if c.More > 0 {
		plus := ""
		if c.MoreAtLeast {
			plus = "+"
		}
		fmt.Fprintf(b, "  … %d%s more\n", c.More, plus)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// tree returns, for each hit, the hits one level deeper reached from it, in hit order. The parent of a hit at
// depth d is the hit at depth d-1 whose own path plus its ID starts the child's path; with an interface call
// the path also holds the dispatch target, which is not a hit itself.
func tree(hits []query.Hit) map[int][]int {
	children := map[int][]int{}
	for j, h := range hits {
		if h.Depth == 1 {
			continue
		}
		for i, p := range hits {
			if p.Depth == h.Depth-1 && len(h.Path) > len(p.Path) && slices.Equal(h.Path[:len(p.Path)], p.Path) &&
				h.Path[len(p.Path)] == p.ID {
				children[i] = append(children[i], j)
				break
			}
		}
	}
	return children
}

// callNotes is what follows a hit's ID: its sites, then how it is reached.
func callNotes(module string, h query.Hit) string {
	parts := []string{sites(h.Sites)}
	if h.Via != "" {
		parts = append(parts, "via "+short(module, h.Via))
	}
	if h.AsValue {
		parts = append(parts, "(as value)")
	}
	if len(h.Dispatch) > 0 {
		ids := make([]string, len(h.Dispatch))
		for i, d := range h.Dispatch {
			ids[i] = short(module, d.ID)
		}
		lead := "interface call → "
		if h.AsValue {
			lead = "→ "
		}
		parts = append(parts, lead+strings.Join(ids, ", "))
	}
	if !h.HasRow {
		parts = append(parts, "(declaration not indexed)")
	}
	return strings.Join(parts, "  ")
}

// sites writes sites grouped by file: "api/handler.go:23,31 main.go:4". They arrive sorted by file and line.
func sites(ss []query.Site) string {
	var b strings.Builder
	for i, s := range ss {
		switch {
		case i == 0:
		case s.File == ss[i-1].File:
			b.WriteString("," + strconv.Itoa(s.Line))
			continue
		default:
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%s:%d", s.File, s.Line)
	}
	return b.String()
}

// Implementations writes what i.Items are to i.Of, one per line.
func Implementations(w io.Writer, module string, i query.Impls) error {
	b := &strings.Builder{}
	fmt.Fprintf(b, "%s %s:\n", head(module, i.Of), i.Relation)
	if len(i.Items) == 0 {
		b.WriteString("  none\n")
	}
	rows := make([]row, len(i.Items))
	for k, r := range i.Items {
		rows[k] = row{indent: 2, id: short(module, r.ID), rest: place(r)}
	}
	writeRows(b, rows)
	_, err := io.WriteString(w, b.String())
	return err
}

// Symbol writes a symbol: its kind and lines, doc, members, then its source with line numbers (or the note
// saying why there is none, and the signature in its place).
func Symbol(w io.Writer, module string, info query.SymbolInfo) error {
	b := &strings.Builder{}
	s := info.Symbol
	writeDeclaration(b, module, s, info.Stale)
	if len(info.Members) > 0 {
		b.WriteString("members:\n")
		kind := 0
		for _, m := range info.Members {
			kind = max(kind, len(m.Kind))
		}
		rows := make([]row, len(info.Members))
		for k, m := range info.Members {
			rows[k] = row{indent: 2, id: short(module, m.ID), rest: fmt.Sprintf("%-*s  %s", kind, m.Kind, place(m))}
		}
		writeRows(b, rows)
	}
	if info.Note != "" {
		fmt.Fprintf(b, "%s\n", info.Note)
		if s.Signature != "" {
			fmt.Fprintf(b, "signature: %s\n", s.Signature)
		}
	}
	if len(info.Source) > 0 {
		b.WriteString("source:\n")
		writeSource(b, s.StartLine, info.Source)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func writeDeclaration(b *strings.Builder, module string, s model.Symbol, stale bool) {
	lines := strconv.Itoa(s.StartLine)
	if s.EndLine > s.StartLine {
		lines += "-" + strconv.Itoa(s.EndLine)
	}
	fmt.Fprintf(b, "%s (%s, %s:%s)", short(module, s.ID), s.Kind, s.File, lines)
	if stale {
		b.WriteString("  [stale]")
	}
	b.WriteByte('\n')
	if s.Doc != "" {
		for _, line := range strings.Split(strings.TrimRight(s.Doc, "\n"), "\n") {
			fmt.Fprintf(b, "  // %s\n", line)
		}
	}
}

func writeSource(b *strings.Builder, start int, source []string) {
	width := len(strconv.Itoa(start + len(source) - 1))
	for k, line := range source {
		fmt.Fprintf(b, "  %*d  %s\n", width, start+k, line)
	}
}

// row is one result line: an indented ID, then the rest in a column aligned across the rows.
type row struct {
	indent   int
	id, rest string
}

func writeRows(b *strings.Builder, rows []row) {
	width := 0
	for _, r := range rows {
		width = max(width, r.indent+len(r.id))
	}
	for _, r := range rows {
		line := strings.Repeat(" ", r.indent) + r.id
		if r.rest != "" {
			line += strings.Repeat(" ", width-len(line)+2) + r.rest
		}
		b.WriteString(line + "\n")
	}
}

// head is a symbol with its kind and where it is declared: "auth#Store (interface, auth/store.go:6)".
func head(module string, r query.Ref) string {
	return fmt.Sprintf("%s (%s, %s)", short(module, r.ID), r.Kind, place(r))
}

// place is where r is declared, or that it has no row.
func place(r query.Ref) string {
	if !r.HasRow {
		return "declaration not indexed"
	}
	return fmt.Sprintf("%s:%d", r.File, r.Line)
}

// short drops the module path from an ID: "example.com/shop/auth#Store" in module example.com/shop is
// "auth#Store", and the module's root package gives "#Main". An ID outside the module is kept whole.
func short(module string, id model.SymbolID) string {
	s := string(id)
	if rest, ok := strings.CutPrefix(s, module); ok && (strings.HasPrefix(rest, "/") || strings.HasPrefix(rest, "#")) {
		return strings.TrimPrefix(rest, "/")
	}
	return s
}
