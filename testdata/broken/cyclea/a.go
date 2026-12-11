// Package cyclea deliberately forms an import cycle with cycleb. go list reports the cycle on this package.
package cyclea

import "example.com/broken/cycleb"

// A calls into cycleb.
func A() int { return cycleb.B() }
