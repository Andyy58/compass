// Exercises init functions: two in this file and two in b.go, each its own symbol.
package inits

var order []string

func init() { order = append(order, "a1") }

// init runs second in this file.
func init() { order = append(order, "a2") }
