// Exercises every shape of use: direct, method, interface, embedded-interface and type-parameter calls, a
// generic call, a conversion, a method value, a keyed literal, a promoted field, a closure, a called func-typed
// var, a standard-library call (dropped and counted), types in signatures and declarations, var initializers
// with several names, a blank var, a blank field, a parenthesized struct, and an init.
package uses

import "strings"

// Stringer is embedded by Wrapped and constrains Show.
type Stringer interface{ String() string }

// Shower embeds Stringer and names Name in a method.
type Shower interface {
	Stringer
	Show(n Name) ID
}

// ID is a named integer, for conversions.
type ID int

// Name is a string with a method.
type Name string

// String returns the name.
func (n Name) String() string { return string(n) }

// Base is embedded by Wrapped.
type Base struct{ Key ID }

// Wrapped embeds a struct and an interface.
type Wrapped struct {
	Base
	Stringer
}

// Guard has a blank field: its type is used by Guard itself.
type Guard struct{ _ Base }

// Boxed is a struct in parentheses: its field still has a row and records its own use.
type Boxed (struct{ Inner Name })

// Pair has two fields set by a keyed literal.
type Pair struct{ Left, Right Name }

// Handler is a func type naming another type.
type Handler func(Name) error

// Gen returns its argument.
func Gen[T any](x T) T { return x }

// Show calls String on a type parameter.
func Show[S Stringer](v S) string { return v.String() }

// Hook is a func-typed var, called in Run.
var Hook = func() {}

// Run uses one of everything.
func Run(w Wrapped, s Stringer) string {
	Hook() // runs the HookFunc first
	id := ID(3)
	p := Pair{Left: "left_side", Right: Name("b")}
	f := p.Left.String
	_ = p.Right.String()
	g := func() string { return s.String() }
	_ = Gen[Name](p.Right)
	_ = Gen(id)
	_ = w.Key
	_ = w.String()
	return strings.ToUpper(f() + g() + Show(p.Left))
}

// One value per name, then one call for both names.
var (
	First, Second = Gen(ID(1)), Pair{}
	Left, Right   = split()
)

func split() (Name, Name) { return "", "" }

var _ Stringer = Name("")

func init() { Hook = func() { _ = Run(Wrapped{}, Name("")) } }
