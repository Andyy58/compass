// This file deliberately declares a different package name from a.go; see a.go.
package other

// B is in the wrong package.
func B() int { return 2 }
