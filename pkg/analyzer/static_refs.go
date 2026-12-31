package analyzer

import (
	"context"
	"errors"

	"code.knabel.dev/zirric-lang/zirric/pkg/ast"
	"code.knabel.dev/zirric-lang/zirric/pkg/pkgmanager"
	"code.knabel.dev/zirric-lang/zirric/pkg/token"
)

func (a *Analyzer) validateStaticRefs(module *ast.ContextModule) []AnalysisError {
	if module == nil || module.Symbols == nil {
		return nil
	}
	var errs []AnalysisError
	walkNode(module, func(node ast.Node) {
		switch n := node.(type) {
		case *ast.DeclImport:
			errs = append(errs, a.validateImport(module, n)...)
		case *ast.DeclUnionMember:
			if err := a.validateStaticRef(module, n.Member, n.TokenLiteral()); err != nil {
				errs = append(errs, *err)
			}
		case *ast.ExprSwitch:
			errs = append(errs, validateExprSwitchDefaultLast(n)...)
		case ast.ExprSwitch:
			errs = append(errs, validateExprSwitchDefaultLast(&n)...)
		case *ast.StmtSwitch:
			errs = append(errs, validateStmtSwitchDefaultLast(n)...)
		case ast.StmtSwitch:
			errs = append(errs, validateStmtSwitchDefaultLast(&n)...)
		}
	})
	return errs
}

func (a *Analyzer) validateImport(module *ast.ContextModule, decl *ast.DeclImport) []AnalysisError {
	if decl == nil {
		return nil
	}
	if a.resolver == nil {
		return nil
	}

	resolved, err := a.resolver.ResolveModule(context.Background(), decl.ModuleName.URI())
	if err != nil || resolved == nil {
		var notInstalled *pkgmanager.DependencyNotInstalledError
		if errors.As(err, &notInstalled) {
			return []AnalysisError{*errDependencyNotInstalled(decl.TokenLiteral(), notInstalled.Names)}
		}
		return []AnalysisError{*errUnknownModule(decl.TokenLiteral(), decl.ModuleName)}
	}
	_, _ = a.Analyze(resolved, true)

	if len(decl.Members) == 0 {
		return nil
	}
	var errs []AnalysisError
	for i := range decl.Members {
		member := decl.Members[i]
		if resolved.Symbols == nil {
			errs = append(errs, *errUnknownImportMember(member.TokenLiteral(), decl.ModuleName, member.Name.Value))
			continue
		}
		sym := resolved.Symbols.Symbols[member.Name.Value]
		if sym == nil || sym.Decl == nil || sym.Decl.ExportScope() != ast.ExportScopePublic {
			errs = append(errs, *errUnknownImportMember(member.TokenLiteral(), decl.ModuleName, member.Name.Value))
		}
	}
	return errs
}

func (a *Analyzer) validateStaticRef(module *ast.ContextModule, ref ast.StaticReference, tok token.Token) *AnalysisError {
	if len(ref) == 0 {
		return errInvalidReference(tok, "the reference is empty")
	}
	head := ref[0].Value
	if len(ref) == 1 {
		if sym := findSymbolByName(module, head); sym != nil && sym.Decl != nil {
			return nil
		}
		return errUnknownReference(ref.TokenLiteral(), ref)
	}
	if sym := findSymbolByName(module, head); sym != nil && sym.Decl != nil {
		if decl, ok := sym.Decl.(*ast.DeclImport); ok {
			if a.resolver == nil {
				return errUnknownReference(ref.TokenLiteral(), ref)
			}
			resolved, err := a.resolver.ResolveModule(context.Background(), decl.ModuleName.URI())
			if err != nil || resolved == nil || resolved.Symbols == nil {
				return errUnknownReference(ref.TokenLiteral(), ref)
			}
			_, _ = a.Analyze(resolved, true)
			return resolveStaticRefInTable(resolved.Symbols, ref[1:], ref, true)
		}
		if sym.ChildTable != nil {
			return resolveStaticRefInTable(sym.ChildTable, ref[1:], ref, false)
		}
		return errUnknownReference(ref.TokenLiteral(), ref)
	}
	if imported := a.findImportedModuleByPrefix(module, ref); imported != nil {
		if a.resolver == nil {
			return errUnknownReference(ref.TokenLiteral(), ref)
		}
		resolved, err := a.resolver.ResolveModule(context.Background(), imported.URI())
		if err != nil || resolved == nil || resolved.Symbols == nil {
			return errUnknownReference(ref.TokenLiteral(), ref)
		}
		_, _ = a.Analyze(resolved, true)
		rest := ref[len(imported):]
		if len(rest) == 0 {
			return errUnknownReference(ref.TokenLiteral(), ref)
		}
		return resolveStaticRefInTable(resolved.Symbols, rest, ref, true)
	}
	return errUnknownReference(ref.TokenLiteral(), ref)
}

func resolveStaticRefInTable(table *ast.SymbolTable, ref ast.StaticReference, full ast.StaticReference, requireExport bool) *AnalysisError {
	if table == nil {
		return errUnknownReference(full.TokenLiteral(), full)
	}
	cur := table
	for i := range ref {
		part := ref[i]
		sym := cur.Symbols[part.Value]
		if sym == nil || sym.Decl == nil {
			return errUnknownReference(part.TokenLiteral(), full)
		}
		if requireExport && sym.Decl.ExportScope() != ast.ExportScopePublic {
			if _, isField := sym.Decl.(ast.DeclField); isField {
				return errNotReferenceable(part.TokenLiteral(), full, part.Value)
			}
			return errNotExported(part.TokenLiteral(), full, part.Value)
		}
		if i+1 < len(ref) {
			if sym.ChildTable == nil {
				return errHasNoMembers(part.TokenLiteral(), full, part.Value)
			}
			cur = sym.ChildTable
		}
	}
	if len(ref) > 0 {
		last := ref[len(ref)-1]
		sym := cur.Symbols[last.Value]
		if sym == nil || sym.Decl == nil {
			return errUnknownReference(last.TokenLiteral(), full)
		}
	}
	return nil
}

func (a *Analyzer) findImportedModuleByPrefix(module *ast.ContextModule, ref ast.StaticReference) ast.ModuleName {
	if module == nil || len(ref) < 2 {
		return nil
	}
	visitImport := func(sym *ast.Symbol) ast.ModuleName {
		if sym == nil || sym.Decl == nil {
			return nil
		}
		imp, ok := sym.Decl.(*ast.DeclImport)
		if !ok {
			return nil
		}
		if hasStaticPrefix(ref, ast.StaticReference(imp.ModuleName)) {
			return imp.ModuleName
		}
		return nil
	}
	for _, sym := range ast.Sorted(module.Symbols.Symbols) {
		if match := visitImport(sym); match != nil {
			return match
		}
	}
	for _, file := range module.Files {
		if file == nil || file.Symbols == nil {
			continue
		}
		for _, sym := range ast.Sorted(file.Symbols.Symbols) {
			if match := visitImport(sym); match != nil {
				return match
			}
		}
	}
	return nil
}

func hasStaticPrefix(ref ast.StaticReference, prefix ast.StaticReference) bool {
	if len(prefix) > len(ref) {
		return false
	}
	for i := range prefix {
		if ref[i].Value != prefix[i].Value {
			return false
		}
	}
	return true
}

func findSymbolByName(module *ast.ContextModule, name string) *ast.Symbol {
	if module == nil {
		return nil
	}
	if module.Symbols != nil {
		if sym := module.Symbols.Symbols[name]; sym != nil && sym.Decl != nil {
			return sym
		}
	}
	for _, file := range module.Files {
		if file == nil || file.Symbols == nil {
			continue
		}
		if sym := file.Symbols.Symbols[name]; sym != nil && sym.Decl != nil {
			return sym
		}
	}
	return nil
}

// walkNode visits node and its descendants once each.
// EnumerateChildNodes already yields every descendant, so recursing into each of them would visit a node at depth d about 2^d times.
func walkNode(node ast.Node, visit func(ast.Node)) {
	if node == nil {
		return
	}
	visit(node)
	if module, ok := node.(*ast.ContextModule); ok {
		// A module yields only its files, not what is in them.
		for _, file := range module.Files {
			if file != nil {
				walkNode(file, visit)
			}
		}
		return
	}
	node.EnumerateChildNodes(visit)
}

func validateExprSwitchDefaultLast(n *ast.ExprSwitch) []AnalysisError {
	var errs []AnalysisError
	for i, c := range n.Cases {
		if c.Kind == ast.SwitchCaseDefault && i < len(n.Cases)-1 {
			errs = append(errs, AnalysisError{
				Token:   c.Token,
				Summary: "default case must be last",
				Details: "the default case _ must be the last case in a switch",
			})
		}
	}
	return errs
}

func validateStmtSwitchDefaultLast(n *ast.StmtSwitch) []AnalysisError {
	var errs []AnalysisError
	for i, c := range n.Cases {
		if c.Kind == ast.SwitchCaseDefault && i < len(n.Cases)-1 {
			errs = append(errs, AnalysisError{
				Token:   c.Token,
				Summary: "default case must be last",
				Details: "the default case _ must be the last case in a switch",
			})
		}
	}
	return errs
}
