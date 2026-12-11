// Package cycleb deliberately forms an import cycle with cyclea; see cyclea.
package cycleb

import "example.com/broken/cyclea"

// B calls into cyclea.
func B() int { return cyclea.A() }
