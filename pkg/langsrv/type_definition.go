package langsrv

import (
	"path/filepath"
	"strings"

	"code.knabel.dev/zirric-lang/zirric/pkg/ast"
	"code.knabel.dev/zirric-lang/zirric/pkg/registry"
	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

// textDocumentTypeDefinition jumps from a value to the declaration of its type: its type hint, a function's return type, or the data a constant is constructed from.
func (ls *zirricLangserver) textDocumentTypeDefinition(
	ctx *glsp.Context,
	params *protocol.TypeDefinitionParams,
) (any, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in textDocumentTypeDefinition: %v", r)
		}
	}()

	path, ok := ls.pathForURI(params.TextDocument.URI)
	if !ok {
		return nil, nil
	}
	decl, scope := ls.declAtPosition(path, params.Position)
	if decl == nil {
		return nil, nil
	}

	ref := typeReferenceOf(decl)
	if len(ref) == 0 {
		return nil, nil
	}
	if loc := ls.locateTypeReference(scope, ref); loc != nil {
		return loc, nil
	}
	return nil, nil
}

// typeScope is where a declaration was written: its module, the file for its imports, and that module's source paths.
type typeScope struct {
	module    *ast.ContextModule
	sf        *ast.SourceFile
	srcToPath map[string]string
	// uris are the names an import of the module may use.
	uris map[registry.LogicalURI]bool
	// dir is the module's workspace directory, or "" for a module outside the workspace.
	dir string
}

// declAtPosition resolves the declaration named at pos, following imports into the module that declares it.
func (ls *zirricLangserver) declAtPosition(path string, pos protocol.Position) (ast.Decl, typeScope) {
	text, err := readFileText(ls.fs, path)
	if err != nil {
		return nil, typeScope{}
	}
	module, _, sourceURIToPath, err := ls.parseModuleFilesForPath(path)
	if err != nil {
		return nil, typeScope{}
	}
	currentSF := findSourceFile(module, string(registry.JoinModuleURI("", path)))
	word, _ := wordAtPosition(text, pos)
	if word == "" {
		return nil, typeScope{}
	}
	cursorOffset := offsetForPosition(text, pos)

	dir := filepath.Dir(path)
	scope := typeScope{module: module, sf: currentSF, srcToPath: sourceURIToPath, uris: currentModuleURIs(ls, dir), dir: dir}
	imported := func(uri registry.LogicalURI, importedMod *ast.ContextModule, srcToPath map[string]string, name string) ast.Decl {
		sym, ok := importedMod.Decls.Resolve(name)
		if !ok || sym.Decl == nil {
			return nil
		}
		scope = typeScope{
			module:    importedMod,
			sf:        declSourceFile(importedMod, sym.Decl),
			srcToPath: srcToPath,
			uris:      map[registry.LogicalURI]bool{uri: true},
			dir:       ls.workspaceDirOf(uri),
		}
		if scope.dir != "" {
			scope.uris = currentModuleURIs(ls, scope.dir)
		}
		return sym.Decl
	}

	if segments, _, isDotChain := dotChainContext(text, pos); isDotChain {
		if imp, ok := findImportDecl(currentSF, segments[0]); ok && len(segments) == 1 {
			importedMod, srcToPath, ok := ls.loadImportedModule(imp)
			if !ok {
				return nil, typeScope{}
			}
			return imported(imp.ModuleName.URI(), importedMod, srcToPath, word), scope
		}
		if chain := ls.resolveDotChain(module, currentSF, path, cursorOffset, segments); chain != nil {
			for _, f := range chain.fields {
				if f.Name.Value == word {
					return f, scope
				}
			}
		}
		return nil, typeScope{}
	}

	sym := ls.resolveWordDecl(module, currentSF, path, cursorOffset, word)
	if sym == nil {
		return nil, typeScope{}
	}
	if dim, ok := asImportMember(sym.Decl); ok {
		importedMod, srcToPath, ok := ls.loadImportMemberModule(dim)
		if !ok {
			return nil, typeScope{}
		}
		return imported(dim.ModuleName.URI(), importedMod, srcToPath, dim.Name.Value), scope
	}
	return sym.Decl, scope
}

// workspaceDirOf is the workspace directory of the module an import names, or "" for a module outside the workspace. It follows the name one directory at a time rather than walking the workspace, since resolving sources calls it for every module file.
func (ls *zirricLangserver) workspaceDirOf(uri registry.LogicalURI) string {
	candidates := []string{string(uri)}
	for _, base := range []registry.LogicalURI{ls.declaredPackageBase(), ls.cavefileName()} {
		if base == "" {
			continue
		}
		if uri == base {
			candidates = append(candidates, "")
		} else if rest, ok := strings.CutPrefix(string(uri), string(base)+"."); ok {
			candidates = append(candidates, rest)
		}
	}
	for _, rel := range candidates {
		if dir, ok := ls.directoryForModulePath(rel); ok && currentModuleURIs(ls, dir)[uri] {
			return dir
		}
	}
	return ""
}

func (ls *zirricLangserver) cavefileName() registry.LogicalURI {
	if ls.orch == nil {
		return ""
	}
	return registry.LogicalURI(ls.orch.Cavefile().Name)
}

// directoryForModulePath finds the directory whose canonical module path is rel, such as "my_lib.sub" for my-lib/sub, holding at least one .zirr file.
func (ls *zirricLangserver) directoryForModulePath(rel string) (string, bool) {
	dir := "."
	if rel != "" {
		for _, segment := range strings.Split(rel, ".") {
			entries, err := ls.fs.ReadDir(dir)
			if err != nil {
				return "", false
			}
			found := false
			for _, e := range entries {
				if e.IsDir() && registry.CanonicalizeModulePath(e.Name()) == segment {
					dir = filepath.Join(dir, e.Name())
					found = true
					break
				}
			}
			if !found {
				return "", false
			}
		}
	}
	entries, err := ls.fs.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".zirr") {
			return dir, true
		}
	}
	return "", false
}

func asImportMember(decl ast.Decl) (ast.DeclImportMember, bool) {
	switch d := decl.(type) {
	case ast.DeclImportMember:
		return d, true
	case *ast.DeclImportMember:
		return *d, true
	}
	return ast.DeclImportMember{}, false
}

func declSourceFile(mod *ast.ContextModule, decl ast.Decl) *ast.SourceFile {
	tok := decl.DeclName().Token
	if tok.Source == nil {
		return nil
	}
	return findSourceFile(mod, tok.Source.File)
}

// typeReferenceOf names the type of the value decl declares, as written: `a.B` is ["a", "B"]. Optional, result and array types name their element, since that is where a reader wants to go.
func typeReferenceOf(decl ast.Decl) []string {
	if hint := typeHintFromDecl(decl); hint != nil {
		return typeExprReference(hint)
	}
	switch d := decl.(type) {
	case *ast.DeclFunc:
		return funcReturnReference(d.ReturnType, d.Impl)
	case ast.DeclFunc:
		return funcReturnReference(d.ReturnType, d.Impl)
	case *ast.DeclExternFunc:
		if d.ReturnType != nil {
			return typeExprReference(d.ReturnType)
		}
	case ast.DeclExternFunc:
		if d.ReturnType != nil {
			return typeExprReference(d.ReturnType)
		}
	case *ast.DeclConstant:
		return constructedType(d.Value)
	case ast.DeclConstant:
		return constructedType(d.Value)
	case *ast.DeclVariable:
		return constructedType(d.Value)
	case ast.DeclVariable:
		return constructedType(d.Value)
	}
	return nil
}

func funcReturnReference(returnType ast.TypeExpr, impl *ast.ExprFunc) []string {
	if returnType == nil && impl != nil {
		returnType = impl.ReturnType
	}
	if returnType == nil {
		return nil
	}
	return typeExprReference(returnType)
}

func typeExprReference(te ast.TypeExpr) []string {
	switch t := te.(type) {
	case ast.TypeExprRef:
		names := make([]string, len(t.Reference))
		for i, id := range t.Reference {
			names[i] = id.Value
		}
		return names
	case ast.TypeExprOption:
		return typeExprReference(t.Element)
	case ast.TypeExprResult:
		return typeExprReference(t.Element)
	case ast.TypeExprArray:
		return typeExprReference(t.Element)
	}
	return nil
}

// constructedType names the callee of a value like `Point(1, 2)` or `geo.Point(1, 2)`; whether it is a type is up to the lookup.
func constructedType(value ast.Expr) []string {
	var call *ast.ExprInvocation
	switch v := value.(type) {
	case *ast.ExprInvocation:
		call = v
	case ast.ExprInvocation:
		call = &v
	default:
		return nil
	}
	switch fn := call.Function.(type) {
	case *ast.ExprIdentifier:
		return []string{fn.Name.Value}
	case ast.ExprIdentifier:
		return []string{fn.Name.Value}
	case *ast.ExprMemberAccess:
		if target, ok := fn.Target.(*ast.ExprIdentifier); ok {
			return []string{target.Name.Value, fn.Property.Value}
		}
	case ast.ExprMemberAccess:
		if target, ok := fn.Target.(*ast.ExprIdentifier); ok {
			return []string{target.Name.Value, fn.Property.Value}
		}
	}
	return nil
}

// locateTypeReference finds the type declaration ref names, as seen from scope.
func (ls *zirricLangserver) locateTypeReference(scope typeScope, ref []string) *protocol.Location {
	decl, srcToPath := ls.resolveTypeReference(scope, ref)
	if decl == nil {
		return nil
	}
	return ls.locationForDeclWithPaths(decl, srcToPath)
}

// resolveTypeReference finds the type declaration ref names, as seen from scope, with the source paths of the module declaring it.
func (ls *zirricLangserver) resolveTypeReference(scope typeScope, ref []string) (ast.Decl, map[string]string) {
	name := ref[len(ref)-1]
	fromModule := func(mod *ast.ContextModule, srcToPath map[string]string, name string) (ast.Decl, map[string]string) {
		sym, _ := mod.Decls.Resolve(name)
		if sym == nil || !isTypeDecl(sym.Decl) {
			return nil, nil
		}
		return sym.Decl, srcToPath
	}
	if len(ref) == 2 && scope.sf != nil {
		if imp, ok := findImportDecl(scope.sf, ref[0]); ok {
			importedMod, srcToPath, ok := ls.loadImportedModule(imp)
			if !ok {
				return nil, nil
			}
			return fromModule(importedMod, srcToPath, name)
		}
	}
	var decl ast.Decl
	if sym, ok := scope.module.Decls.Resolve(name); ok && sym.Decl != nil {
		decl = sym.Decl
	}
	// The prelude, like `import m { T }`, reaches a module as import members.
	if dim, ok := asImportMember(decl); ok {
		importedMod, srcToPath, ok := ls.loadImportMemberModule(dim)
		if !ok {
			return nil, nil
		}
		return fromModule(importedMod, srcToPath, dim.Name.Value)
	}
	if !isTypeDecl(decl) {
		return nil, nil
	}
	return decl, scope.srcToPath
}

func isTypeDecl(decl ast.Decl) bool {
	switch decl.(type) {
	case *ast.DeclData, ast.DeclData, *ast.DeclUnion, ast.DeclUnion, *ast.DeclExternType, ast.DeclExternType, *ast.DeclAttr, ast.DeclAttr:
		return true
	}
	return false
}
