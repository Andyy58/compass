package render

import (
	"fmt"
	"io"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/andyy58/compass/internal/query"
)

// Explore writes hits in the rank order supplied by query, returning any write error.
// The heading, source blocks and omitted count share a budget of four runes per token.
// Stale hits and hits with missing or oversized source use one line. When that line
// no longer fits, "… N more" counts the rest. The heading yields to the count,
// and a budget too small for the count gets just "…". A nonpositive budget writes nothing.
func Explore(w io.Writer, module string, result query.Explored, budget int) error {
	if budget <= 0 {
		return nil
	}
	left := min(budget, math.MaxInt/4) * 4
	var b strings.Builder
	add := func(text string, reserve int) bool {
		n := utf8.RuneCountInString(text)
		if n+reserve > left {
			return false
		}
		b.WriteString(text)
		left -= n
		return true
	}
	more := func(n int) string {
		if n == 0 {
			return ""
		}
		return fmt.Sprintf("  … %d more\n", n)
	}
	heading := "explore: " + strings.Join(result.Terms, " ") + "\n"
	if len(result.Hits) == 0 {
		if !add(heading+"  none\n", 0) {
			add("none", 0)
		}
	} else {
		// Omit a long heading if it would crowd out even the count.
		add(heading, utf8.RuneCountInString(more(len(result.Hits))))
	}
	afterSource := false
	for i, h := range result.Hits {
		// Leave space to count the tail if the next hit does not fit.
		reserve := utf8.RuneCountInString(more(len(result.Hits) - i - 1))
		if len(h.Source) > 0 && !h.Stale {
			var block strings.Builder
			block.WriteByte('\n')
			writeDeclaration(&block, module, h.Symbol, false)
			writeSource(&block, h.Symbol.StartLine, h.Source)
			if add(block.String(), reserve) {
				afterSource = true
				continue
			}
		}
		line := summary(module, h)
		if afterSource {
			line = "\n" + line
			afterSource = false
		}
		if !add(line, reserve) {
			if !add(more(len(result.Hits)-i), 0) {
				add("…\n", 0)
			}
			break
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func summary(module string, hit query.ExploreHit) string {
	s := hit.Symbol
	line := fmt.Sprintf("%s  %s  %s:%d", short(module, s.ID), s.Kind, s.File, s.StartLine)
	if hit.Stale {
		line += "  [stale]"
	}
	if s.Signature != "" {
		line += "  " + s.Signature
	}
	if s.Doc != "" {
		line += "  // " + strings.Join(strings.Fields(s.Doc), " ")
	}
	return line + "\n"
}
