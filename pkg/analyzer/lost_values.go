package analyzer

import (
	"fmt"

	"github.com/zirric-lang/zirric/pkg/ast"
	"github.com/zirric-lang/zirric/pkg/token"
)

// checkLostValues reports two shapes whose value is certainly not the one that was written: a function declaring a result whose body ends in a statement that produces none, and a `for` inside a `for` expression that adds an always empty Array on every pass.
// Both are warnings, since the program runs; it just computes something other than what it says.
func (a *Analyzer) checkLostValues(module *ast.ContextModule) []AnalysisError {
	var errs []AnalysisError
	for _, file := range module.Files {
		if file == nil {
			continue
		}
		file.EnumerateChildNodes(func(child ast.Node) {
			switch n := child.(type) {
			case ast.ExprFunc:
				errs = append(errs, checkFunctionEnding(&n)...)
			case *ast.ExprFunc:
				errs = append(errs, checkFunctionEnding(n)...)
			case ast.ExprFor:
				errs = append(errs, checkNestedForExprs(n.Body)...)
			case *ast.ExprFor:
				errs = append(errs, checkNestedForExprs(n.Body)...)
			}
		})
	}
	return errs
}

// checkFunctionEnding reports a function that declares a result but ends in a `for` loop or a declaration, which return nothing to whoever gets past them.
func checkFunctionEnding(f *ast.ExprFunc) []AnalysisError {
	if f.ReturnType == nil || len(f.Impl) == 0 {
		return nil
	}
	// Void asks for nothing, and Any accepts the nothing such a body returns, so neither is certainly wrong.
	switch f.ReturnType.TypeExpression() {
	case "Void", "Any":
		return nil
	}
	last := f.Impl[len(f.Impl)-1]
	var what, fix string
	switch last.(type) {
	case ast.StmtFor, *ast.StmtFor:
		what, fix = "a for loop", "write `return for …` to return what the loop collects, or return a value after it"
	case ast.DeclConstant, *ast.DeclConstant:
		what, fix = "a const declaration", "return the value after declaring it"
	case ast.DeclVariable, *ast.DeclVariable:
		what, fix = "a var declaration", "return the value after declaring it"
	default:
		return nil
	}
	name := "this function"
	if f.Name != "" {
		name = f.Name
	}
	return []AnalysisError{{
		Token:    last.TokenLiteral(),
		Summary:  "missing return value",
		Details:  fmt.Sprintf("%s declares -> %s, but its body ends in %s, which produces no value, so a call that gets this far returns void; %s", name, f.ReturnType.TypeExpression(), what, fix),
		Severity: AnalysisSeverityWarning,
	}}
}

// checkNestedForExprs reports a `for` written directly in the body of a `for` expression whose own body only assigns.
// Inside a `for` expression such a loop is a `for` expression too, so it adds its result to the outer one on every pass, and with nothing but assignments in it that result is always an empty Array.
func checkNestedForExprs(body ast.ExprForBody) []AnalysisError {
	var errs []AnalysisError
	for _, stmt := range body.Stmts {
		exprStmt, ok := stmt.(*ast.StmtExpr)
		if !ok {
			continue
		}
		var inner ast.ExprForBody
		var tok token.Token
		switch n := exprStmt.Expr.(type) {
		case ast.ExprFor:
			inner, tok = n.Body, n.Token
		case *ast.ExprFor:
			inner, tok = n.Body, n.Token
		default:
			continue
		}
		if !onlyAssigns(inner.Stmts) {
			continue
		}
		errs = append(errs, AnalysisError{
			Token:    tok,
			Summary:  "empty array added",
			Details:  "this for is part of the for expression around it, so it adds an Array to the result on every pass, and since its body only assigns, that Array is always empty; to loop for the assignments, do it before the for expression or in a function of its own",
			Severity: AnalysisSeverityWarning,
		})
	}
	return errs
}

// onlyAssigns reports whether a non-empty block holds nothing but assignments, which add nothing to a for expression's result.
func onlyAssigns(stmts ast.Block) bool {
	if len(stmts) == 0 {
		return false
	}
	for _, stmt := range stmts {
		switch stmt.(type) {
		case *ast.StmtAssign:
		default:
			return false
		}
	}
	return true
}
