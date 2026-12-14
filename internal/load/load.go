package load

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/modfile"
	"golang.org/x/tools/go/packages"
)

// Status says how complete a package's facts are, decided by an ordered rule (see statusOf).
type Status string

// The statuses a package can have, from best to worst.
const (
	StatusOK         Status = "ok"          // no errors
	StatusTypeErrors Status = "type_errors" // parsed, but type checking reported errors
	StatusParseError Status = "parse_error" // at least one file failed to parse
	StatusLoadFailed Status = "load_failed" // go list reported an error and no file was parsed
)

// Result is one module's packages, loaded.
type Result struct {
	Module   string    // module path from go.mod, e.g. "example.com/shop"
	Root     string    // absolute, cleaned module root
	Packages []Package // packages of this module only, sorted by Path

	members map[string]bool // import paths of every package of the module, loaded or not
}

// InModule returns a test for whether an import path is a package of the module, whichever patterns were
// loaded. Use it, not the module path as a prefix: a nested module (its own go.mod,
// go.opentelemetry.io/otel/trace inside otel) shares the prefix but is a dependency.
func (r Result) InModule() func(pkgPath string) bool {
	return func(pkgPath string) bool { return r.members[pkgPath] }
}

// Package is one loaded package of the module, with paths relative to Result.Root.
type Package struct {
	Path   string   // import path, e.g. "example.com/shop/auth"
	Name   string   // package name, e.g. "auth"
	Dir    string   // directory relative to Root, forward slashes; "." for the root package
	Files  []File   // GoFiles, sorted by Path
	Status Status   // how complete its facts are
	Errors []string // "<file:line:col>: <msg>", paths relative to Root, sorted and de-duplicated

	// Sources holds the bytes each syntax tree was parsed from, index for index with Pkg.Syntax, so extract
	// can read declarations' text without I/O.
	Sources []Source

	Pkg *packages.Package // the analyzer's output for later steps; never stored, never leaves extract/link
}

// File is one Go file of a package as it was read: what M3 compares to find the files that changed.
type File struct {
	Path    string    // relative to Root, forward slashes
	Hash    string    // first 16 hex characters of the SHA-256 of its bytes; "" if they could not be read
	Size    int64     // bytes hashed; 0 if the file could not be read
	ModTime time.Time // zero if unknown: not stat'ed, or modified while the load ran
}

// FilePaths returns the paths of p's files, in order.
func (p Package) FilePaths() []string {
	out := make([]string, len(p.Files))
	for i, f := range p.Files {
		out[i] = f.Path
	}
	return out
}

// Source is the exact text one syntax file was parsed from.
type Source struct {
	File string // relative to Root, forward slashes (absolute if outside Root, e.g. cgo output)
	Text []byte // nil if the bytes were not captured
}

const loadMode = packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports |
	packages.NeedModule | packages.NeedTypes | packages.NeedSyntax | packages.NeedTypesInfo

// Load parses and type-checks the packages matching patterns in the module rooted at dir. dir must hold a
// go.mod. Errors inside packages do not fail the load; they are reported in each Package's Status and Errors.
func Load(ctx context.Context, dir string, patterns []string) (Result, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return Result{}, fmt.Errorf("load: %w", err)
	}
	module, err := readModulePath(root)
	if err != nil {
		return Result{}, err
	}
	srcs := &sources{start: time.Now(), byFile: map[string][]byte{}, modTime: map[string]time.Time{}}
	cfg := &packages.Config{Mode: loadMode, Context: ctx, Dir: root, Tests: false, ParseFile: srcs.parse}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return Result{}, fmt.Errorf("load %s: %w", root, err)
	}
	res := Result{Module: module, Root: root, members: map[string]bool{}}
	for _, p := range pkgs {
		if inModule(p, module) {
			res.Packages = append(res.Packages, convert(p, root, module, srcs))
			res.members[p.PkgPath] = true
		}
	}
	slices.SortFunc(res.Packages, func(a, b Package) int { return strings.Compare(a.Path, b.Path) })
	if !slices.Equal(patterns, []string{"./..."}) {
		if err := addMembers(ctx, root, module, res.members); err != nil {
			return Result{}, err
		}
	}
	return res, nil
}

// addMembers adds the import path of every package of the module to members, for a load of only some of
// them. It asks for names and modules only, so nothing is parsed or type-checked.
func addMembers(ctx context.Context, root, module string, members map[string]bool) error {
	cfg := &packages.Config{Mode: packages.NeedName | packages.NeedModule, Context: ctx, Dir: root}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return fmt.Errorf("list %s: %w", root, err)
	}
	for _, p := range pkgs {
		if inModule(p, module) {
			members[p.PkgPath] = true
		}
	}
	return nil
}

// readModulePath returns the module path declared in root's go.mod.
func readModulePath(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%s is not a module root: no go.mod; "+
			"compass indexes one module and needs the folder that holds its go.mod", root)
	}
	if err != nil {
		return "", fmt.Errorf("load: %w", err)
	}
	module := modfile.ModulePath(data)
	if module == "" {
		return "", fmt.Errorf("%s: go.mod declares no module path", filepath.Join(root, "go.mod"))
	}
	return module, nil
}

// inModule reports whether p belongs to the module being indexed.
func inModule(p *packages.Package, module string) bool {
	if p.Module != nil {
		return p.Module.Path == module
	}
	return p.PkgPath == module || strings.HasPrefix(p.PkgPath, module+"/")
}

// convert builds a Package from the analyzer's package, with paths made relative to root.
func convert(p *packages.Package, root, module string, srcs *sources) Package {
	files := make([]File, 0, len(p.GoFiles))
	for _, f := range p.GoFiles {
		files = append(files, srcs.file(f, root))
	}
	slices.SortFunc(files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return Package{
		Path:    p.PkgPath,
		Name:    p.Name,
		Dir:     packageDir(p, root, module),
		Files:   files,
		Status:  statusOf(p),
		Errors:  renderErrors(withoutCompilerEcho(p), root),
		Sources: srcs.forSyntax(p, root),
		Pkg:     p,
	}
}

// sources records the bytes go/packages parses, keyed by the file name it passes (absolute).
type sources struct {
	mu      sync.Mutex
	start   time.Time // when the load began
	byFile  map[string][]byte
	modTime map[string]time.Time // zero when unknown: see parse
}

// parse is a packages.Config.ParseFile that keeps src. It parses exactly as go/packages does by default
// (golang.org/x/tools/go/packages, newLoader). go/packages calls it from several goroutines at once.
func (s *sources) parse(fset *token.FileSet, filename string, src []byte) (*ast.File, error) {
	// go/packages read src before this call, so a save in between would pair a new time with old bytes, and M3
	// would then see the file as unchanged. A time before the load began proves src is that version; a later
	// one is recorded as unknown (zero), which M3 treats as changed.
	var mtime time.Time
	if info, err := os.Stat(filename); err == nil && info.ModTime().Before(s.start) {
		mtime = info.ModTime()
	}
	s.mu.Lock()
	s.byFile[filename], s.modTime[filename] = src, mtime
	s.mu.Unlock()
	const mode = parser.AllErrors | parser.ParseComments
	return parser.ParseFile(fset, filename, src, mode)
}

// file returns the facts of the Go file at the absolute path name: the hash and size of the bytes go/packages
// parsed, and the modification time parse recorded. A file that was not parsed (a package that failed to load)
// is stat'ed, then read, under the same rule: its time is kept only if it is before the load began. A save
// between the stat and the read leaves an old time with new bytes, which can only look changed.
func (s *sources) file(name, root string) File {
	f := File{Path: relPath(root, name)}
	s.mu.Lock()
	text, ok := s.byFile[name]
	f.ModTime = s.modTime[name]
	s.mu.Unlock()
	if !ok {
		info, err := os.Stat(name)
		if err != nil {
			return f
		}
		if text, err = os.ReadFile(name); err != nil {
			return f
		}
		if info.ModTime().Before(s.start) {
			f.ModTime = info.ModTime()
		}
	}
	sum := sha256.Sum256(text)
	f.Hash, f.Size = hex.EncodeToString(sum[:])[:16], int64(len(text))
	return f
}

// forSyntax returns p's sources aligned with p.Syntax, named by the file each tree records.
func (s *sources) forSyntax(p *packages.Package, root string) []Source {
	if len(p.Syntax) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Source, len(p.Syntax))
	for i, f := range p.Syntax {
		tf := p.Fset.File(f.Pos())
		if tf == nil {
			continue
		}
		out[i] = Source{File: relPath(root, tf.Name()), Text: s.byFile[tf.Name()]}
	}
	return out
}

// packageDir returns p's directory relative to root, taken from its files, or from its import path when it
// has none (a folder holding only test files).
func packageDir(p *packages.Package, root, module string) string {
	for _, files := range [][]string{p.GoFiles, p.CompiledGoFiles, p.OtherFiles} {
		if len(files) > 0 {
			return relPath(root, filepath.Dir(files[0]))
		}
	}
	if rest, ok := strings.CutPrefix(p.PkgPath, module+"/"); ok {
		return rest
	}
	return "."
}

// statusOf says how complete p's facts will be. A list error only means load_failed when no file was parsed:
// a package with syntax trees is extracted from them whatever go list said about it.
func statusOf(p *packages.Package) Status {
	has := func(kinds ...packages.ErrorKind) bool {
		return slices.ContainsFunc(p.Errors, func(e packages.Error) bool { return slices.Contains(kinds, e.Kind) })
	}
	switch {
	case len(p.Syntax) == 0 && has(packages.ListError, packages.UnknownError):
		return StatusLoadFailed
	case has(packages.ParseError):
		return StatusParseError
	case has(packages.TypeError):
		return StatusTypeErrors
	default:
		return StatusOK
	}
}

// withoutCompilerEcho returns p's errors minus the compiler's report on p, when p has parse or type errors of
// its own. Without NeedDeps, go/packages runs `go list -export`, which compiles each package; a failed compile
// comes back as one position-less ListError, "# <pkgpath>\n<compiler output>", restating what go/parser and
// go/types already reported with exact positions. Ours win. With no parse or type errors of our own the block
// is kept: it is then the only clue (embed, cgo, linkname problems). Display only; status ignores this.
func withoutCompilerEcho(p *packages.Package) []packages.Error {
	if !slices.ContainsFunc(p.Errors, func(e packages.Error) bool {
		return e.Kind == packages.ParseError || e.Kind == packages.TypeError
	}) {
		return p.Errors
	}
	header := "# " + p.PkgPath
	return slices.DeleteFunc(slices.Clone(p.Errors), func(e packages.Error) bool {
		return e.Kind == packages.ListError && (e.Pos == "" || e.Pos == "-") &&
			(e.Msg == header || strings.HasPrefix(e.Msg, header+"\n"))
	})
}

// renderErrors formats errors as "<pos>: <msg>" with positions relative to root, sorted and de-duplicated.
// Absolute paths under root inside messages are made relative too, so output doesn't depend on the machine.
func renderErrors(errs []packages.Error, root string) []string {
	if len(errs) == 0 {
		return nil
	}
	prefix := root + string(filepath.Separator)
	out := make([]string, 0, len(errs))
	for _, e := range errs {
		msg := strings.ReplaceAll(e.Msg, prefix, "")
		if e.Pos == "" || e.Pos == "-" {
			out = append(out, msg)
			continue
		}
		out = append(out, relPos(root, e.Pos)+": "+msg)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// relPos makes the file part of a "file:line:col" position relative to root, if the file is inside root.
func relPos(root, pos string) string {
	if !strings.HasPrefix(pos, root+string(filepath.Separator)) {
		return pos
	}
	return filepath.ToSlash(strings.TrimPrefix(pos, root+string(filepath.Separator)))
}

// relPath returns path relative to root with forward slashes, or path unchanged if it is outside root.
func relPath(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(rel)
}
