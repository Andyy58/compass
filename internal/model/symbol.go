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

	// BodyWords is the words of the body (a function's block, a var or const's value): identifiers, string
	// literals and comments, split and lowercased, space-joined in source order with repeats kept (they weigh
	// in BM25). Dropped: err, nil, true, false, single letters and digit-only words. "" if there is no body.
	// It is stored only in the symbol's search document (SearchDoc.BodyWords), not in the symbols table.
	BodyWords string
}

// How says how a use refers to its target.
type How string

// The ways a symbol can be used (docs/design.md § Uses).
const (
	HowCall      How = "call"       // a call to a function or concrete method
	HowIfaceCall How = "iface_call" // a call to a method declared in an interface: dispatch decides what runs
	HowOther     How = "other"      // anything else: a type named, a field read or set, a method value, a conversion
)

// Use is one place where a symbol refers to another symbol of the module.
type Use struct {
	From SymbolID // the symbol whose body, initializer, signature or declaration holds the reference
	To   SymbolID // the symbol referred to
	File string   // relative to the repo root, forward slashes
	Line int      // line of the referring identifier
	How  How
}

// PackageFacts is everything extracted from one package, labelled with that package.
type PackageFacts struct {
	Package      string      // import path of the package the facts came from
	Symbols      []Symbol    // sorted by ID
	Uses         []Use       // sorted by From, File, Line, To, How; one row per occurrence, so rows may repeat
	Docs         []SearchDoc // sorted by ID; one per symbol that gets a document
	ExternalUses int         // references to symbols outside the module, dropped rather than stored
}

// SearchDoc is the text keyword search matches one symbol by (docs/design.md § Search documents). Funcs,
// methods, structs, interfaces, other named types, vars and consts get one; fields and interface methods do
// not, their signatures and comments are in their parent's Doc. Every column is words.Split output, space-joined:
// it is indexed, never displayed.
type SearchDoc struct {
	ID        SymbolID // the symbol the document is for
	NameWords string   // the name with its parent type's: "token valid"
	PathWords string   // the package path minus the module prefix (its directory), and the file base name: "auth token"
	Signature string   // the signature's words: "func t token valid now int64 bool"
	Doc       string   // the doc comment's words, then each field's or interface method's signature and comment
	BodyWords string   // Symbol.BodyWords
}

// Rel says what an Implements row relates.
type Rel string

// The relations of the global pass (docs/design.md § Implements / dispatch).
const (
	RelImplements Rel = "implements"    // From is a type, To an interface it implements (through T or *T)
	RelDispatch   Rel = "dispatches_to" // From is an interface method, To a concrete method a call to it can run
)

// Implements is one fact of the global pass. These rows belong to no package: they depend on every package.
type Implements struct {
	Rel  Rel
	From SymbolID
	To   SymbolID
}
