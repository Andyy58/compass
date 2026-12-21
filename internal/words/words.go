package words

import (
	"strings"
	"unicode"
)

// Split splits text into lowercase words: first on anything that is not a letter or digit, then each piece on
// case changes, with digits kept on the word before them (docs/design.md § Search documents):
//
//	HandleLogin → handle login     HTTPServer → http server     userID → user id
//	sha256Sum   → sha256 sum       user_id    → user id         "not found: %s" → not found s
//
// It drops nothing; callers filter.
func Split(text string) []string {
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

// Join returns Split(text) joined by single spaces: the form a document column is stored in.
func Join(text string) string { return strings.Join(Split(text), " ") }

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

// Query returns the words a search for text looks for: Split, then stopwords and repeats dropped, in the
// order they first appear. If every word is a stopword, all of them are kept (repeats still dropped), so a
// query such as "is it" still searches for something.
//
//	"Login fails when the token is expired" → login fails token expired
func Query(text string) []string {
	var kept, all []string
	seen := map[string]bool{}
	for _, w := range Split(text) {
		if seen[w] {
			continue
		}
		seen[w] = true
		all = append(all, w)
		if !isStopword(w) {
			kept = append(kept, w)
		}
	}
	if len(kept) == 0 {
		return all
	}
	return kept
}

// stopwords are common English words that say nothing about which code is meant. Words that do in code are
// left out on purpose: not (not found), no, new, get, set, all, any, error.
const stopwords = " a an and are as at be been but by can could do does did for from had has have how i if in " +
	"into is it its me my of on or should so that the their them then there these they this those to was " +
	"we were what when where which while who why will with would you your "

func isStopword(w string) bool { return strings.Contains(stopwords, " "+w+" ") }
