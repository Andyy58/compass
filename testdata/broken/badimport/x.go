// Package badimport deliberately imports example.com/broken/nope, which does not exist. It still parses, so it
// comes out type_errors ("could not import"); the not-found error sits on the placeholder import.
package badimport

import "example.com/broken/nope"

// Run uses the missing package.
func Run() { nope.Do() }
