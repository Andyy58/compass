// Exercises embedding: an embedded struct field (value and pointer, local and imported), and an interface
// embedding another interface, whose methods are not repeated as rows.
package embed

import "sync"

// Base is embedded in Wrapper.
type Base struct {
	ID int
}

// Wrapper embeds Base and a mutex.
type Wrapper struct {
	Base
	*sync.Mutex
	Extra string
}

// Reader reads.
type Reader interface {
	Read(p []byte) (n int, err error)
}

// ReadCloser embeds Reader and adds Close.
type ReadCloser interface {
	Reader
	// Close releases the reader.
	Close() error
}
