// Exercises var and const declarations: ungrouped, grouped, multi-name, the blank name, iota with
// implicit repetition, typed and untyped constants, and a group's comment shared by its single name.
package values

// Level is a severity, counted with iota.
type Level int

// The levels, lowest first.
const (
	Debug Level = iota // most detail
	Info
	_ // reserved
	Warn
)

// MaxRetries bounds retries.
const MaxRetries = 3

// Greeting is typed explicitly.
const Greeting string = "hello"

var (
	// Count is documented on its own spec.
	Count int
	a, b  = 1, "two"
	_     = a
)

// Only has the group's comment because the group declares one name.
var (
	Only = []string{"x"}
)
