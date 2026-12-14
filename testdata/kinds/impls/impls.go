// Exercises the implements pass: value and pointer receivers, a promoted method, a struct embedding an
// interface, an interface embedding another, a type implementing two interfaces, an empty, a constraint and a
// generic interface (all skipped), a generic type, an alias (skipped), and a method promoted from a
// standard-library type, whose dispatch target is outside the module.
package impls

import "bytes"

// Getter is implemented by ByVal, ByPtr, Base, Promoted (through Base) and EmbedsGetter.
type Getter interface{ Get(id string) (int, error) }

// Reader is embedded by ReadCloser.
type Reader interface{ Read() string }

// ReadCloser embeds Reader: Read's dispatch rows start from Reader.Read.
type ReadCloser interface {
	Reader
	Close()
}

// Any is empty: every type implements it, so it is skipped.
type Any interface{}

// Number is a constraint, not a method set: skipped.
type Number interface{ ~int | ~float64 }

// Source is generic: it matches nothing until instantiated, so it is skipped.
type Source[T any] interface{ Get(id string) (T, error) }

// Lener is implemented by the generic List.
type Lener interface{ Len() int }

// Writer is implemented by Buffered through a method of bytes.Buffer.
type Writer interface{ Write(p []byte) (int, error) }

// ByVal implements Getter and ReadCloser with value receivers.
type ByVal struct{}

func (ByVal) Get(id string) (int, error) { return 0, nil }
func (ByVal) Read() string               { return "" }
func (ByVal) Close()                     {}

// ByPtr implements Getter only through *ByPtr.
type ByPtr struct{}

func (*ByPtr) Get(id string) (int, error) { return 0, nil }

// Promoted implements Getter through Base.Get.
type Promoted struct{ Base }

// Base gives Promoted its Get.
type Base struct{}

func (Base) Get(id string) (int, error) { return 0, nil }

// EmbedsGetter implements Getter, but what runs depends on the Getter it holds: no dispatch row.
type EmbedsGetter struct{ Getter }

// List is generic; *List implements Lener.
type List[T any] struct{ items []T }

func (l *List[T]) Len() int { return len(l.items) }

// Same is an alias: it would repeat ByVal's rows, so it is skipped.
type Same = ByVal

// Buffered implements Writer through bytes.Buffer.Write, which is outside the module.
type Buffered struct{ *bytes.Buffer }
