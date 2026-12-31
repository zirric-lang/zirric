package analyzer

import "code.knabel.dev/zirric-lang/zirric/pkg/ast"

func (a *Analyzer) resolveIdentifiers(module *ast.ContextModule) {
	if module == nil || module.Symbols == nil || module.Decls == nil {
		return
	}
	r := newIdentifierResolver()
	for _, sym := range ast.Sorted(module.Decls.Symbols) {
		if sym == nil || sym.Decl == nil {
			continue
		}
		r.resolve(sym.Decl, symbolsForPromotedDecl(module, sym.Decl))
	}

	for _, file := range module.Files {
		if file == nil || file.Symbols == nil || file.Decls == nil {
			continue
		}
		for _, sym := range ast.Sorted(file.Decls.Symbols) {
			if sym == nil || sym.Decl == nil {
				continue
			}
			r.resolve(sym.Decl, file.Symbols)
		}
		for _, stmt := range file.Statements {
			r.resolve(stmt, file.Symbols)
		}
	}
}

// symbolsForPromotedDecl returns the symbol table to use when resolving a module.Decls.Symbols entry's own value/body.
// DeclFunc handles this itself (resolveNode uses n.Impl.Symbols, its own properly file-parented table), but DeclConstant/DeclVariable have no such per-declaration table — when exported (ast.DeclTable.Insert promotes them into the module-level table instead of leaving them in their file's own table), module.Symbols is their only entry point here, and it's the *flattened* module-wide view, which doesn't include the declaring file's own imports (imports stay file-local, never promoted).
// So a top-level `const x = someImport.member` would fail to resolve someImport with "undefined identifier".
// Find the declaring file's own symbol table instead, by matching source file paths (mirrors compiler.sourceFileSymbols' same file-matching pattern).
func symbolsForPromotedDecl(module *ast.ContextModule, decl ast.Decl) *ast.SymbolTable {
	switch decl.(type) {
	case *ast.DeclConstant, *ast.DeclVariable:
	default:
		return module.Symbols
	}
	declSource := decl.TokenLiteral().Source
	if declSource == nil {
		return module.Symbols
	}
	for _, file := range module.Files {
		if file == nil || file.Symbols == nil {
			continue
		}
		fileSource := file.TokenLiteral().Source
		if fileSource != nil && fileSource.File == declSource.File {
			return file.Symbols
		}
	}
	return module.Symbols
}

// identifierResolver resolves the names below a node, each in the scope it sits in.
//
// EnumerateChildNodes yields every descendant, not only the children, so a walk that recursed into each of them would reach a node at depth d about 2^d times; resolve enumerates once and leaves the descendants to that.
// A function or for expression opens a scope and resolves its own contents, once: the enumeration reaches it before its contents, so the first time is the one that carries the innermost scope.
type identifierResolver struct {
	seen map[any]struct{}
}

func newIdentifierResolver() *identifierResolver {
	return &identifierResolver{seen: map[any]struct{}{}}
}

func (r *identifierResolver) resolve(node ast.Node, symbols *ast.SymbolTable) {
	if node == nil {
		return
	}
	if r.resolveOne(node, symbols) {
		return
	}
	node.EnumerateChildNodes(func(child ast.Node) {
		r.resolveOne(child, symbols)
	})
}

// resolveOne resolves node itself, and reports whether it opens a scope, whose contents it has resolved on its own.
func (r *identifierResolver) resolveOne(node ast.Node, symbols *ast.SymbolTable) bool {
	switch n := node.(type) {
	case *ast.ExprIdentifier:
		if n.Symbol != nil || symbols == nil {
			return false
		}
		n.Symbol = symbols.LookupIdentifier(n.Name)
		return false
	case *ast.DeclAttrInstance:
		if symbols != nil {
			symbols.LookupRef(n.Reference, ast.RequireAttribute(n))
		}
		for _, arg := range n.Arguments {
			r.resolve(arg, symbols)
		}
		return true
	case *ast.ExprFunc:
		if !r.firstVisit(n) {
			return true
		}
		funcSymbols := n.Symbols
		if funcSymbols == nil {
			funcSymbols = symbols
		}
		for _, param := range n.Parameters {
			r.resolve(param, funcSymbols)
		}
		for _, stmt := range n.Impl {
			r.resolve(stmt, funcSymbols)
		}
		return true
	case *ast.DeclFunc:
		if len(n.Attributes) > 0 {
			r.resolve(n.Attributes, symbols)
		}
		if n.Impl != nil {
			r.resolve(n.Impl, n.Impl.Symbols)
		}
		return true
	case ast.ExprFor:
		r.resolveExprFor(&n, symbols)
		return true
	case *ast.ExprFor:
		r.resolveExprFor(n, symbols)
		return true
	}
	return false
}

func (r *identifierResolver) firstVisit(key any) bool {
	if _, ok := r.seen[key]; ok {
		return false
	}
	r.seen[key] = struct{}{}
	return true
}

func (r *identifierResolver) resolveExprFor(node *ast.ExprFor, symbols *ast.SymbolTable) {
	if node == nil {
		return
	}
	// A for expression is usually held by value, so its body's table is what identifies it.
	if key := exprForKey(node); key != nil && !r.firstVisit(key) {
		return
	}
	if node.Condition != nil {
		r.resolve(node.Condition, symbols)
	}
	if node.CollectionExpr != nil {
		r.resolve(node.CollectionExpr, symbols)
	}
	bodySymbols := node.Body.Symbols
	if bodySymbols == nil && node.Body.DeclsTable != nil {
		bodySymbols = node.Body.DeclsTable.Resolved
	}
	for _, decl := range node.Body.Decls {
		r.resolve(decl, bodySymbols)
	}
	for _, stmt := range node.Body.Stmts {
		r.resolve(stmt, bodySymbols)
	}
}

// exprForKey identifies a for expression whether it is held by value or by pointer, or is nil when it has no table of its own to go by.
func exprForKey(node *ast.ExprFor) any {
	if node.Body.DeclsTable != nil {
		return node.Body.DeclsTable
	}
	if node.Body.Symbols != nil {
		return node.Body.Symbols
	}
	return nil
}
