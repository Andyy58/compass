package query

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"github.com/andyy58/compass/internal/model"
)

type checkedFile struct {
	data []byte // only kept for hits that need source
	note string // nonempty when the indexed line numbers cannot be trusted
}

// checkFile verifies the whole file: edits above a declaration can move it.
// For source hits, hash the exact bytes we will show so an editor save cannot
// swap in different lines between verification and display.
func checkFile(root string, row model.File, wantSource bool) checkedFile {
	if row.Hash == "" {
		return checkedFile{note: "source not shown: no indexed file hash"}
	}
	path := filepath.Join(root, filepath.FromSlash(row.Path))
	info, err := os.Stat(path)
	if err != nil {
		return checkedFile{note: fmt.Sprintf("source not shown: %v", err)}
	}
	if !info.Mode().IsRegular() {
		return checkedFile{note: "source not shown: the path is no longer a regular file"}
	}
	if !wantSource && row.MTime != 0 && info.ModTime().UnixNano() == row.MTime && info.Size() == row.Size {
		return checkedFile{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return checkedFile{note: fmt.Sprintf("source not shown: %v", err)}
	}
	// Match model.File.Hash as written by load: the first 16 hex digits of SHA-256.
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:8]) != row.Hash {
		return checkedFile{note: "source not shown: the file has changed since it was indexed"}
	}
	if wantSource {
		return checkedFile{data: data}
	}
	return checkedFile{}
}
