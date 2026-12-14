package extract

import (
	"strings"
	"testing"
)

func TestSplitWords(t *testing.T) {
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
		if got := strings.Join(splitWords(tc.in), " "); got != tc.want {
			t.Errorf("splitWords(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestKeepBodyWord(t *testing.T) {
	for word, want := range map[string]bool{
		"token": true, "id": true, "sha256": true,
		"err": false, "nil": false, "true": false, "false": false, "s": false, "256": false,
	} {
		if got := keepBodyWord(word); got != want {
			t.Errorf("keepBodyWord(%q) = %v, want %v", word, got, want)
		}
	}
}
