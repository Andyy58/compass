// Package typeerr deliberately holds a type error: it calls Prase, which is not defined.
package typeerr

// Run calls a function that does not exist.
func Run(raw string) error {
	return Prase(raw)
}

// Good is correct, so importers that use only it are fine.
func Good() int { return 1 }
