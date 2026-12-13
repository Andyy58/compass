package model

// SymbolID names a symbol across the whole index, as a full-path string:
//
//	example.com/shop/auth#Parse          package-level func, var, const or type
//	example.com/shop/auth#Token.Valid    method, interface method or struct field
//	example.com/shop/auth#init@auth/x.go init function (#2, #3 for more in the same file)
//
// The format is in docs/design.md § Symbols.
type SymbolID string

// Kind says what sort of declaration a symbol is.
type Kind string

// The kinds of symbol.
const (
	KindFunc        Kind = "func"         // package-level function, init included
	KindMethod      Kind = "method"       // method declared on a named type
	KindStruct      Kind = "struct"       // named type whose underlying type is a struct
	KindInterface   Kind = "interface"    // named type whose underlying type is an interface
	KindType        Kind = "type"         // any other named type, and aliases
	KindIfaceMethod Kind = "iface_method" // method written in a named interface
	KindField       Kind = "field"        // field of a named struct, embedded fields included
	KindVar         Kind = "var"          // package-level variable
	KindConst       Kind = "const"        // package-level constant
)

// Symbol is one named declaration that code outside its function can point at.
type Symbol struct {
	ID        SymbolID // "example.com/shop/auth#Token.Valid"
	Kind      Kind     // see the Kind constants
	Name      string   // "Valid"
	Parent    SymbolID // owning type for methods, fields and interface methods; "" otherwise
	Pkg       string   // "example.com/shop/auth"
	File      string   // "auth/token.go", relative to the repo root, forward slashes
	StartLine int      // first line of the declaration (not its doc comment)
	EndLine   int      // last line of the declaration
	Signature string   // the declaration as written, minus its body, whitespace collapsed
	Doc       string   // the comment directly above; for fields also the line comment
	Hash      string   // first 16 hex characters of SHA-256 of the declaration's source with its doc
}

// PackageFacts is everything extracted from one package, labelled with that package. Uses join it in step 3
// and search documents in step 7.
type PackageFacts struct {
	Package string   // import path of the package the facts came from
	Symbols []Symbol // sorted by ID
}
