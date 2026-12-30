package langsrv

import (
	"path/filepath"
	"slices"
	"strings"

	"code.knabel.dev/zirric-lang/zirric/pkg/ast"
	"code.knabel.dev/zirric-lang/zirric/pkg/registry"
	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

func (ls *zirricLangserver) textDocumentPrepareCallHierarchy(
	ctx *glsp.Context,
	params *protocol.CallHierarchyPrepareParams,
) ([]protocol.CallHierarchyItem, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in textDocumentPrepareCallHierarchy: %v", r)
		}
	}()

	path, ok := ls.pathForURI(params.TextDocument.URI)
	if !ok {
		return nil, nil
	}
	decl, scope := ls.declAtPosition(path, params.Position)
	if !isFuncDecl(decl) {
		return nil, nil
	}
	item, ok := ls.callHierarchyItem(decl, scope.srcToPath)
	if !ok {
		return nil, nil
	}
	return []protocol.CallHierarchyItem{item}, nil
}

// callHierarchyIncomingCalls lists the declarations whose code calls the item, each with the call sites.
func (ls *zirricLangserver) callHierarchyIncomingCalls(
	ctx *glsp.Context,
	params *protocol.CallHierarchyIncomingCallsParams,
) ([]protocol.CallHierarchyIncomingCall, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in callHierarchyIncomingCalls: %v", r)
		}
	}()

	path, ok := ls.pathForURI(params.Item.URI)
	if !ok {
		return nil, nil
	}
	refs := ls.resolveSymbolReferences(path, params.Item.SelectionRange.Start)
	if refs == nil {
		return nil, nil
	}

	var calls []protocol.CallHierarchyIncomingCall
	callerIndex := make(map[string]int)
	for _, loc := range refs.locations {
		refPath, ok := ls.pathForURI(loc.URI)
		if !ok {
			continue
		}
		text, err := ls.readSourceText(refPath)
		if err != nil {
			continue
		}
		_, end := loc.Range.IndexesIn(text)
		if !isCalledAt(text, end) {
			continue
		}
		caller, ok := ls.enclosingDeclItem(refPath, text, loc.Range)
		if !ok {
			continue
		}
		key := string(caller.URI) + "#" + caller.Name
		i, seen := callerIndex[key]
		if !seen {
			i = len(calls)
			callerIndex[key] = i
			calls = append(calls, protocol.CallHierarchyIncomingCall{From: caller})
		}
		calls[i].FromRanges = append(calls[i].FromRanges, loc.Range)
	}
	return calls, nil
}

// callHierarchyOutgoingCalls lists the functions the item's body calls, each with the call sites.
func (ls *zirricLangserver) callHierarchyOutgoingCalls(
	ctx *glsp.Context,
	params *protocol.CallHierarchyOutgoingCallsParams,
) ([]protocol.CallHierarchyOutgoingCall, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in callHierarchyOutgoingCalls: %v", r)
		}
	}()

	path, ok := ls.pathForURI(params.Item.URI)
	if !ok {
		return nil, nil
	}
	text, err := readFileText(ls.fs, path)
	if err != nil {
		return nil, nil
	}
	module, parseErrs, sourceURIToPath, err := ls.parseModuleFilesForPath(path)
	if err != nil || moduleHasParseErrors(parseErrs) {
		return nil, nil
	}
	ls.analyzeModule(module)
	sf := findSourceFile(module, string(registry.JoinModuleURI("", path)))
	decl, _ := ls.declAtPosition(path, params.Item.SelectionRange.Start)
	if sf == nil || !isFuncDecl(decl) {
		return nil, nil
	}

	var calls []protocol.CallHierarchyOutgoingCall
	calleeIndex := make(map[string]int)
	walkASTNode(decl, func(node ast.Node) {
		var call *ast.ExprInvocation
		switch n := node.(type) {
		case *ast.ExprInvocation:
			call = n
		case ast.ExprInvocation:
			call = &n
		default:
			return
		}
		callee, srcToPath, name, ok := ls.resolveCallee(call.Function, sf, sourceURIToPath, isFuncDecl)
		nameTok := name.Token
		if !ok || nameTok.Source == nil || nameTok.Source.File != sf.Path {
			return
		}
		item, ok := ls.callHierarchyItem(callee, srcToPath)
		if !ok {
			return
		}
		key := string(item.URI) + "#" + item.Name
		i, seen := calleeIndex[key]
		if !seen {
			i = len(calls)
			calleeIndex[key] = i
			calls = append(calls, protocol.CallHierarchyOutgoingCall{To: item})
		}
		r := rangeForOffsets(text, nameTok.Source.Offset, nameTok.Source.Offset+len(nameTok.Literal))
		if !slices.Contains(calls[i].FromRanges, r) {
			calls[i].FromRanges = append(calls[i].FromRanges, r)
		}
	})
	return calls, nil
}

// resolveCallee finds the declaration accept takes that a call names, as `f(…)`, an imported `f(…)` or `alias.f(…)`, with the source paths of its module and the token naming it at the call.
func (ls *zirricLangserver) resolveCallee(fn ast.Expr, sf *ast.SourceFile, srcToPath map[string]string, accept func(ast.Decl) bool) (ast.Decl, map[string]string, ast.Identifier, bool) {
	var ident *ast.ExprIdentifier
	switch f := fn.(type) {
	case *ast.ExprIdentifier:
		ident = f
	case ast.ExprIdentifier:
		ident = &f
	case *ast.ExprMemberAccess:
		target, ok := f.Target.(*ast.ExprIdentifier)
		if !ok {
			return nil, nil, ast.Identifier{}, false
		}
		imp, ok := findImportDecl(sf, target.Name.Value)
		if !ok {
			return nil, nil, ast.Identifier{}, false
		}
		mod, modPaths, ok := ls.loadImportedModule(imp)
		if !ok {
			return nil, nil, ast.Identifier{}, false
		}
		sym, ok := mod.Decls.Resolve(f.Property.Value)
		if !ok || !accept(sym.Decl) {
			return nil, nil, ast.Identifier{}, false
		}
		return sym.Decl, modPaths, f.Property, true
	default:
		return nil, nil, ast.Identifier{}, false
	}
	if ident.Symbol == nil || ident.Symbol.Original() == nil {
		return nil, nil, ast.Identifier{}, false
	}
	decl := ident.Symbol.Original().Decl
	if dim, ok := asImportMember(decl); ok {
		mod, modPaths, ok := ls.loadImportMemberModule(dim)
		if !ok {
			return nil, nil, ast.Identifier{}, false
		}
		sym, ok := mod.Decls.Resolve(dim.Name.Value)
		if !ok {
			return nil, nil, ast.Identifier{}, false
		}
		decl, srcToPath = sym.Decl, modPaths
	}
	if !accept(decl) {
		return nil, nil, ast.Identifier{}, false
	}
	return decl, srcToPath, ident.Name, true
}

// isCalledAt reports whether the name ending at offset is called, followed by an argument list.
func isCalledAt(text string, offset int) bool {
	rest := strings.TrimLeft(text[min(offset, len(text)):], " \t")
	return strings.HasPrefix(rest, "(")
}

func isFuncDecl(decl ast.Decl) bool {
	switch decl.(type) {
	case *ast.DeclFunc, ast.DeclFunc, *ast.DeclExternFunc, ast.DeclExternFunc:
		return true
	}
	return false
}

// callHierarchyItem describes decl, whose name token's file srcToPath maps to a readable path.
func (ls *zirricLangserver) callHierarchyItem(decl ast.Decl, srcToPath map[string]string) (protocol.CallHierarchyItem, bool) {
	tok := decl.DeclName().Token
	if tok.Source == nil {
		return protocol.CallHierarchyItem{}, false
	}
	path, ok := srcToPath[tok.Source.File]
	if !ok {
		return protocol.CallHierarchyItem{}, false
	}
	text, err := ls.readSourceText(path)
	if err != nil {
		return protocol.CallHierarchyItem{}, false
	}
	whole, ok := tokenSpan(decl, tok.Source.File)
	if !ok {
		return protocol.CallHierarchyItem{}, false
	}
	whole = closeOpenSyntax(text, whole)
	kind := protocol.SymbolKindFunction
	switch decl.(type) {
	case *ast.DeclConstant, ast.DeclConstant:
		kind = protocol.SymbolKindConstant
	case *ast.DeclVariable, ast.DeclVariable:
		kind = protocol.SymbolKindVariable
	case *ast.DeclData, ast.DeclData:
		kind = protocol.SymbolKindStruct
	}
	item := protocol.CallHierarchyItem{
		Name:           tok.Literal,
		Kind:           kind,
		URI:            ls.fileURI(path),
		Range:          rangeForOffsets(text, whole.start, whole.end),
		SelectionRange: rangeForOffsets(text, tok.Source.Offset, tok.Source.Offset+len(tok.Literal)),
	}
	if ov, ok := decl.(ast.Overviewable); ok {
		if detail := firstLine(ov.DeclOverview()); detail != "" {
			item.Detail = &detail
		}
	}
	return item, true
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// enclosingDeclItem describes the top-level declaration of path whose source holds r.
func (ls *zirricLangserver) enclosingDeclItem(path, text string, r protocol.Range) (protocol.CallHierarchyItem, bool) {
	module, _, srcToPath, err := ls.parseModuleFilesForPath(path)
	if err != nil {
		return protocol.CallHierarchyItem{}, false
	}
	sf := findSourceFile(module, string(registry.JoinModuleURI("", filepath.ToSlash(path))))
	if sf == nil {
		return protocol.CallHierarchyItem{}, false
	}
	start, end := r.IndexesIn(text)
	for _, decl := range fileDecls(module, sf) {
		s, ok := tokenSpan(decl, sf.Path)
		if !ok {
			continue
		}
		s = closeOpenSyntax(text, s)
		if s.start <= start && end <= s.end {
			return ls.callHierarchyItem(decl, srcToPath)
		}
	}
	return protocol.CallHierarchyItem{}, false
}
