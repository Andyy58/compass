// Exercises type declarations: a generic struct with a field and a pointer-receiver method, a value-receiver
// method, an alias, a named func type, an alias to a struct literal (no field rows), a named non-struct
// type, and a struct field with a tag and a line comment.
package types

// List is a generic linked list.
type List[T any] struct {
	head *node[T]
	Len  int // number of elements
}

type node[T any] struct {
	val  T
	next *node[T]
}

// Push adds v at the front.
func (l *List[T]) Push(v T) {
	l.head = &node[T]{val: v, next: l.head}
	l.Len++
}

// ID names a record.
type ID string

// String returns the ID as written (a value receiver).
func (id ID) String() string { return string(id) }

// Handler handles one event.
type Handler func(name string, n int) error

// Ints is an alias.
type Ints = List[int]

// Point is an alias to a struct literal: it has no field rows.
type Point = struct{ X, Y int }

// Record has a tagged field and a multi-name field.
type Record struct {
	// Name is the display name.
	Name string `json:"name"` // shown in lists
	A, B int
}
