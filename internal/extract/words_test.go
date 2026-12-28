package extract

import "testing"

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
