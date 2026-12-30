package langsrv

import (
	"slices"

	"code.knabel.dev/zirric-lang/zirric/pkg/ast"
	"code.knabel.dev/zirric-lang/zirric/pkg/registry"
	"github.com/tliron/glsp"
)

// textDocumentInlayHint names the parameter or field each positional argument fills, and the return type of a call a `const` or `var` without a type hint holds.
func (ls *zirricLangserver) textDocumentInlayHint(ctx *glsp.Context, params *inlayHintParams) ([]inlayHint, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in textDocumentInlayHint: %v", r)
		}
	}()

	path, ok := ls.pathForURI(params.TextDocument.URI)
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
	if sf == nil {
		return nil, nil
	}
	from, to := offsetForPosition(text, params.Range.Start), offsetForPosition(text, params.Range.End)

	hints := []inlayHint{}
	seen := make(map[int]bool)
	add := func(offset int, hint inlayHint) {
		if offset < from || offset > to || seen[offset] {
			return
		}
		seen[offset] = true
		hint.Position = positionForOffset(text, offset)
		hints = append(hints, hint)
	}
	walkASTNode(sf, func(node ast.Node) {
		switch n := node.(type) {
		case *ast.ExprInvocation:
			ls.parameterHints(n, sf, sourceURIToPath, text, add)
		case ast.ExprInvocation:
			ls.parameterHints(&n, sf, sourceURIToPath, text, add)
		case *ast.DeclConstant:
			ls.returnTypeHint(n.Name, n.TypeHint, n.Value, sf, sourceURIToPath, add)
		case ast.DeclConstant:
			ls.returnTypeHint(n.Name, n.TypeHint, n.Value, sf, sourceURIToPath, add)
		case *ast.DeclVariable:
			ls.returnTypeHint(n.Name, n.TypeHint, n.Value, sf, sourceURIToPath, add)
		case ast.DeclVariable:
			ls.returnTypeHint(n.Name, n.TypeHint, n.Value, sf, sourceURIToPath, add)
		}
	})
	slices.SortFunc(hints, func(a, b inlayHint) int {
		if a.Position.Line != b.Position.Line {
			return int(a.Position.Line) - int(b.Position.Line)
		}
		return int(a.Position.Character) - int(b.Position.Character)
	})
	return hints, nil
}

func (ls *zirricLangserver) parameterHints(call *ast.ExprInvocation, sf *ast.SourceFile, srcToPath map[string]string, text string, add func(int, inlayHint)) {
	if len(call.Arguments) == 0 {
		return
	}
	callee, _, name, ok := ls.resolveCallee(call.Function, sf, srcToPath, func(d ast.Decl) bool { return len(positionalNames(d)) > 0 })
	if !ok || name.Token.Source == nil || name.Token.Source.File != sf.Path {
		return
	}
	names := positionalNames(callee)
	for i, arg := range call.Arguments {
		if i >= len(names) {
			return
		}
		if names[i] == "" || isIdentifierNamed(arg, names[i]) {
			continue
		}
		s, ok := tokenSpan(arg, sf.Path)
		if !ok {
			continue
		}
		s = closeOpenSyntax(text, s)
		add(s.start, inlayHint{Label: names[i] + ":", Kind: inlayHintKindParameter, PaddingRight: true})
	}
}

// positionalNames lists what a call's arguments fill: a function's parameters or a data type's fields.
func positionalNames(decl ast.Decl) []string {
	var names []string
	switch d := decl.(type) {
	case *ast.DeclFunc:
		if d.Impl != nil {
			for _, p := range d.Impl.Parameters {
				names = append(names, p.Name.Value)
			}
		}
	case ast.DeclFunc:
		if d.Impl != nil {
			for _, p := range d.Impl.Parameters {
				names = append(names, p.Name.Value)
			}
		}
	case *ast.DeclExternFunc:
		for _, p := range d.Parameters {
			names = append(names, p.Name.Value)
		}
	case ast.DeclExternFunc:
		for _, p := range d.Parameters {
			names = append(names, p.Name.Value)
		}
	case *ast.DeclData:
		for _, f := range d.Fields {
			names = append(names, f.Name.Value)
		}
	case ast.DeclData:
		for _, f := range d.Fields {
			names = append(names, f.Name.Value)
		}
	}
	return names
}

// isIdentifierNamed reports an argument that already says which parameter it fills, such as `name` passed as `name`.
func isIdentifierNamed(arg ast.Expr, name string) bool {
	switch a := arg.(type) {
	case *ast.ExprIdentifier:
		return a.Name.Value == name
	case ast.ExprIdentifier:
		return a.Name.Value == name
	}
	return false
}

// returnTypeHint shows the declared return type of the function a hintless `const` or `var` is initialized by calling.
func (ls *zirricLangserver) returnTypeHint(name ast.Identifier, hint ast.TypeExpr, value ast.Expr, sf *ast.SourceFile, srcToPath map[string]string, add func(int, inlayHint)) {
	tok := name.Token
	if hint != nil || tok.Source == nil || tok.Source.File != sf.Path {
		return
	}
	var call *ast.ExprInvocation
	switch v := value.(type) {
	case *ast.ExprInvocation:
		call = v
	case ast.ExprInvocation:
		call = &v
	default:
		return
	}
	callee, _, _, ok := ls.resolveCallee(call.Function, sf, srcToPath, isFuncDecl)
	if !ok {
		return
	}
	var returnType ast.TypeExpr
	switch d := callee.(type) {
	case *ast.DeclFunc:
		returnType = d.ReturnType
		if returnType == nil && d.Impl != nil {
			returnType = d.Impl.ReturnType
		}
	case ast.DeclFunc:
		returnType = d.ReturnType
		if returnType == nil && d.Impl != nil {
			returnType = d.Impl.ReturnType
		}
	case *ast.DeclExternFunc:
		returnType = d.ReturnType
	case ast.DeclExternFunc:
		returnType = d.ReturnType
	}
	if returnType == nil {
		return
	}
	add(tok.Source.Offset+len(tok.Literal), inlayHint{Label: ": " + returnType.TypeExpression(), Kind: inlayHintKindType})
}
