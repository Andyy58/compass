package words

import (
	"strings"
	"testing"
)

func TestSplit(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"HandleLogin", "handle login"},
		{"HTTPServer", "http server"},
		{"userID", "user id"},
		{"sha256Sum", "sha256 sum"},
		{"ErrNotFound", "err not found"},
		{"user_id", "user id"},
		{"parseJSON2", "parse json2"},
		{"IDs", "ids"},
		{"userIDs", "user ids"},
		{"URLsByHost", "urls by host"},
		{"APIService", "api service"},
		{`token "abc" not found: %s!`, "token abc not found s"},
		{"// TODO(andy): x", "todo andy x"},
		{"", ""},
	} {
		if got := Join(tc.in); got != tc.want {
			t.Errorf("Join(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestQuery(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"Login fails when the token is expired", "login fails token expired"}, // stopwords dropped
		{"expired token", "expired token"},
		{"HandleLogin handles login", "handle login handles"}, // split like identifiers; repeats dropped
		{"token not found", "token not found"},                // "not" matters in code
		{"is it", "is it"},                                    // all stopwords: all kept
		{"the the", "the"},
		{"", ""},
		{"?!", ""},
	} {
		if got := strings.Join(Query(tc.in), " "); got != tc.want {
			t.Errorf("Query(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestStopwordsList(t *testing.T) {
	if !strings.HasPrefix(stopwords, " ") || !strings.HasSuffix(stopwords, " ") {
		t.Fatal("stopwords must start and end with a space, or its first and last words never match")
	}
	for _, w := range strings.Fields(stopwords) {
		if Join(w) != w {
			t.Errorf("stopword %q is not one lowercase word, so no query word can equal it", w)
		}
	}
}
