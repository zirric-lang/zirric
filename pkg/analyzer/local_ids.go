package analyzer

import "code.knabel.dev/zirric-lang/zirric/pkg/ast"

func (a *Analyzer) assignLocalIDs(module *ast.ContextModule) {
	if module == nil {
		return
	}
	seen := map[any]struct{}{}

	for _, file := range module.Files {
		if file == nil || file.Symbols == nil {
			continue
		}
		counter := 0
		assignLocalIDsInBlock(file.Symbols, &counter, file.Statements, seen)
		for _, sym := range ast.Sorted(file.Symbols.Symbols) {
			if sym == nil || sym.Decl == nil {
				continue
			}
			assignLocalIDsInDecl(file.Symbols, &counter, sym.Decl, seen)
			recordLocalSlots(sym, counter)
		}
		file.Symbols.LocalSlots = max(file.Symbols.LocalSlots, counter)
	}

	if module.Symbols != nil {
		counter := 0
		for _, sym := range ast.Sorted(module.Symbols.Symbols) {
			if sym == nil || sym.Decl == nil {
				continue
			}
			assignLocalIDsInDecl(module.Symbols, &counter, sym.Decl, seen)
			recordLocalSlots(sym, counter)
		}
		module.Symbols.LocalSlots = max(module.Symbols.LocalSlots, counter)
	}

	walkNode(module, func(node ast.Node) {
		fn, ok := node.(*ast.ExprFunc)
		if !ok {
			return
		}
		if _, ok := seen[fn]; ok {
			return
		}
		seen[fn] = struct{}{}
		assignFunctionLocals(fn, seen)
	})
}

// recordLocalSlots notes that the slots below counter may be used in the frame computing sym's value; the counter runs on across declarations, so this may reserve more than the value itself uses, never less.
func recordLocalSlots(sym *ast.Symbol, counter int) {
	for _, s := range []*ast.Symbol{sym, sym.Original()} {
		s.LocalSlots = max(s.LocalSlots, counter)
	}
}

func assignFunctionLocals(fn *ast.ExprFunc, seen map[any]struct{}) {
	if fn == nil || fn.Symbols == nil {
		return
	}
	counter := 0
	for _, param := range fn.Parameters {
		assignLocalSymbol(fn.Symbols, param.Name.Value, &counter)
	}
	assignLocalIDsInBlock(fn.Symbols, &counter, fn.Impl, seen)
	fn.Symbols.LocalSlots = counter
}

func assignLocalIDsInDecl(symbols *ast.SymbolTable, counter *int, decl ast.Decl, seen map[any]struct{}) {
	switch d := decl.(type) {
	case *ast.DeclVariable:
		assignLocalIDsInExpr(symbols, counter, d.Value, seen)
	case *ast.DeclConstant:
		assignLocalIDsInExpr(symbols, counter, d.Value, seen)
	case *ast.DeclFunc:
		if d.Impl == nil {
			return
		}
		if _, ok := seen[d.Impl]; ok {
			return
		}
		seen[d.Impl] = struct{}{}
		assignFunctionLocals(d.Impl, seen)
	}
}

func assignLocalIDsInBlock(symbols *ast.SymbolTable, counter *int, block ast.Block, seen map[any]struct{}) {
	for _, stmt := range block {
		assignLocalIDsInStmt(symbols, counter, stmt, seen)
	}
}

func assignLocalIDsInStmt(symbols *ast.SymbolTable, counter *int, stmt ast.Statement, seen map[any]struct{}) {
	switch s := stmt.(type) {
	case *ast.DeclVariable:
		if s.ExportScope() == ast.ExportScopeLocal {
			assignLocalSymbol(symbols, s.Name.Value, counter)
		}
		assignLocalIDsInExpr(symbols, counter, s.Value, seen)
	case *ast.DeclConstant:
		if s.ExportScope() == ast.ExportScopeLocal {
			assignLocalSymbol(symbols, s.Name.Value, counter)
		}
		assignLocalIDsInExpr(symbols, counter, s.Value, seen)
	case *ast.StmtExpr:
		assignLocalIDsInExpr(symbols, counter, s.Expr, seen)
	case ast.StmtIf:
		assignLocalIDsInExpr(symbols, counter, s.Condition, seen)
		assignLocalIDsInBlock(symbols, counter, s.IfBlock, seen)
		for _, elif := range s.ElseIf {
			assignLocalIDsInExpr(symbols, counter, elif.Condition, seen)
			assignLocalIDsInBlock(symbols, counter, elif.Block, seen)
		}
		assignLocalIDsInBlock(symbols, counter, s.ElseBlock, seen)
	case ast.StmtFor:
		if s.CollectionIdent != nil {
			assignLocalSymbol(symbols, s.CollectionIdent.Value, counter)
		}
		if s.Condition != nil {
			assignLocalIDsInExpr(symbols, counter, s.Condition, seen)
		}
		if s.CollectionExpr != nil {
			assignLocalIDsInExpr(symbols, counter, s.CollectionExpr, seen)
		}
		assignLocalIDsInBlock(symbols, counter, s.Body, seen)
	case ast.StmtSwitch:
		assignLocalIDsInExpr(symbols, counter, s.Value, seen)
		for _, c := range s.Cases {
			if c.Pattern != nil {
				assignLocalIDsInExpr(symbols, counter, c.Pattern, seen)
			}
			assignLocalIDsInBlock(symbols, counter, c.Body, seen)
		}
	case *ast.StmtReturn:
		if s.Expr != nil {
			assignLocalIDsInExpr(symbols, counter, s.Expr, seen)
		}
	}
}

func assignLocalIDsInExpr(symbols *ast.SymbolTable, counter *int, expr ast.Expr, seen map[any]struct{}) {
	if expr == nil {
		return
	}
	switch e := expr.(type) {
	case *ast.ExprFunc:
		if _, ok := seen[e]; ok {
			return
		}
		seen[e] = struct{}{}
		assignFunctionLocals(e, seen)
		return
	case ast.ExprFor:
		assignLocalIDsInExprFor(&e, symbols, counter, seen)
		return
	case *ast.ExprFor:
		assignLocalIDsInExprFor(e, symbols, counter, seen)
		return
	}
	// EnumerateChildNodes yields every descendant, so each is handled where it is met, without walking below it again.
	expr.EnumerateChildNodes(func(child ast.Node) {
		assignLocalIDsAt(symbols, counter, child, seen)
	})
}

// assignLocalIDsAt handles one node met while enumerating an expression's descendants: a scope it opens is handled whole, anything else only for the name it declares.
func assignLocalIDsAt(symbols *ast.SymbolTable, counter *int, node ast.Node, seen map[any]struct{}) {
	switch n := node.(type) {
	case *ast.ExprFunc, ast.ExprFor, *ast.ExprFor:
		assignLocalIDsInExpr(symbols, counter, n.(ast.Expr), seen)
	case *ast.DeclVariable:
		if n.ExportScope() == ast.ExportScopeLocal {
			assignLocalSymbol(symbols, n.Name.Value, counter)
		}
	case *ast.DeclConstant:
		if n.ExportScope() == ast.ExportScopeLocal {
			assignLocalSymbol(symbols, n.Name.Value, counter)
		}
	case ast.StmtFor:
		if n.CollectionIdent != nil {
			assignLocalSymbol(symbols, n.CollectionIdent.Value, counter)
		}
	case *ast.DeclFunc:
		if n.Impl == nil {
			return
		}
		if _, ok := seen[n.Impl]; ok {
			return
		}
		seen[n.Impl] = struct{}{}
		assignFunctionLocals(n.Impl, seen)
	}
}

func assignLocalIDsInExprFor(node *ast.ExprFor, symbols *ast.SymbolTable, counter *int, seen map[any]struct{}) {
	if node == nil {
		return
	}
	if node.CollectionExpr != nil {
		assignLocalIDsInExpr(symbols, counter, node.CollectionExpr, seen)
	}
	if node.Condition != nil {
		assignLocalIDsInExpr(symbols, counter, node.Condition, seen)
	}
	bodySymbols := node.Body.Symbols
	if bodySymbols == nil && node.Body.DeclsTable != nil {
		bodySymbols = node.Body.DeclsTable.Resolved
	}
	if bodySymbols == nil {
		bodySymbols = symbols
	}
	if node.CollectionIdent != nil {
		assignLocalSymbol(bodySymbols, node.CollectionIdent.Value, counter)
	}
	for _, decl := range node.Body.Decls {
		if decl.ExportScope() == ast.ExportScopeLocal {
			assignLocalSymbol(bodySymbols, decl.DeclName().Value, counter)
		}
		switch d := decl.(type) {
		case *ast.DeclVariable:
			assignLocalIDsInExpr(bodySymbols, counter, d.Value, seen)
		case *ast.DeclConstant:
			assignLocalIDsInExpr(bodySymbols, counter, d.Value, seen)
		}
	}
	assignLocalIDsInBlock(bodySymbols, counter, node.Body.Stmts, seen)
}

func assignLocalSymbol(symbols *ast.SymbolTable, name string, counter *int) {
	if symbols == nil || counter == nil {
		return
	}
	sym := symbols.Symbols[name]
	if sym == nil || sym.Decl == nil {
		return
	}
	if sym.LocalId != nil {
		return
	}
	id := *counter
	*counter = *counter + 1
	sym.LocalId = &id
}
