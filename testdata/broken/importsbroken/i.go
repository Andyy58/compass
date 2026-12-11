// Package importsbroken deliberately imports a package with a type error (typeerr) and uses only a correct
// function from it. It should still load ok: breakage in an import must not make it load_failed.
package importsbroken

import "example.com/broken/typeerr"

// One returns typeerr.Good().
func One() int { return typeerr.Good() }
