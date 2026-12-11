// Package mixedpkg deliberately holds a load error: its two files declare different package names (mixedpkg
// and other). go list reports it, but both files still parse, so it comes out type_errors, not load_failed.
package mixedpkg

// A is a correct function in the expected package.
func A() int { return 1 }
