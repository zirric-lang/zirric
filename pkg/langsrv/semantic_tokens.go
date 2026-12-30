package langsrv

import (
	"slices"
	"unicode/utf8"

	"code.knabel.dev/zirric-lang/zirric/pkg/ast"
	"code.knabel.dev/zirric-lang/zirric/pkg/registry"
	"code.knabel.dev/zirric-lang/zirric/pkg/token"
	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

// Semantic tokens only color identifiers by what they name; keywords, strings, numbers and comments are left to the client's lexer.
var semanticTokenTypes = []string{
	"namespace", "type", "class", "enum", "struct", "parameter", "variable", "property", "function", "decorator",
}

var semanticTokenModifiers = []string{"declaration", "readonly", "defaultLibrary"}

const (
	modDeclaration = 1 << iota
	modReadonly
	modDefaultLibrary
)

func semanticTokensLegend() protocol.SemanticTokensLegend {
	return protocol.SemanticTokensLegend{TokenTypes: semanticTokenTypes, TokenModifiers: semanticTokenModifiers}
}

func tokenTypeIndex(name string) int {
	return slices.Index(semanticTokenTypes, name)
}

type semanticToken struct {
	offset, length int
	typ            int
	mods           int
}

func (ls *zirricLangserver) textDocumentSemanticTokensFull(ctx *glsp.Context, params *protocol.SemanticTokensParams) (*protocol.SemanticTokens, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in textDocumentSemanticTokensFull: %v", r)
		}
	}()
	return ls.semanticTokens(params.TextDocument.URI, nil)
}

func (ls *zirricLangserver) textDocumentSemanticTokensRange(ctx *glsp.Context, params *protocol.SemanticTokensRangeParams) (any, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in textDocumentSemanticTokensRange: %v", r)
		}
	}()
	return ls.semanticTokens(params.TextDocument.URI, &params.Range)
}

func (ls *zirricLangserver) semanticTokens(uri protocol.DocumentUri, within *protocol.Range) (*protocol.SemanticTokens, error) {
	empty := &protocol.SemanticTokens{Data: []protocol.UInteger{}}
	path, ok := ls.pathForURI(uri)
	if !ok {
		return empty, nil
	}
	text, err := readFileText(ls.fs, path)
	if err != nil {
		return empty, nil
	}
	module, parseErrs, sourceURIToPath, err := ls.parseModuleFilesForPath(path)
	if err != nil {
		return empty, nil
	}
	// Error recovery can leave nodes the analyzer cannot walk; declarations still color without it.
	if !moduleHasParseErrors(parseErrs) {
		ls.analyzeModule(module)
	}
	sf := findSourceFile(module, string(registry.JoinModuleURI("", path)))
	if sf == nil {
		return empty, nil
	}

	c := &semanticCollector{ls: ls, sf: sf, scope: typeScope{module: module, sf: sf, srcToPath: sourceURIToPath}, tokens: map[int]semanticToken{}, members: map[string]ast.Decl{}}
	// Declarations go first, so a name is colored as what it declares even where a reference shares its token.
	walkASTNode(sf, c.declaration)
	walkASTNode(sf, c.reference)

	tokens := make([]semanticToken, 0, len(c.tokens))
	from, to := 0, len(text)
	if within != nil {
		from, to = offsetForPosition(text, within.Start), offsetForPosition(text, within.End)
	}
	for _, t := range c.tokens {
		if t.offset >= from && t.offset+t.length <= to && t.offset+t.length <= len(text) {
			tokens = append(tokens, t)
		}
	}
	slices.SortFunc(tokens, func(a, b semanticToken) int { return a.offset - b.offset })
	return &protocol.SemanticTokens{Data: encodeSemanticTokens(text, tokens)}, nil
}

// encodeSemanticTokens writes tokens in the protocol's relative form: line delta, start delta, length, type, modifiers.
func encodeSemanticTokens(text string, tokens []semanticToken) []protocol.UInteger {
	data := make([]protocol.UInteger, 0, len(tokens)*5)
	var prevLine, prevChar protocol.UInteger
	lastEnd := -1
	for _, t := range tokens {
		if t.offset < lastEnd {
			continue
		}
		start := positionForOffset(text, t.offset)
		end := positionForOffset(text, t.offset+t.length)
		if start.Line != end.Line {
			continue
		}
		deltaChar := start.Character
		if start.Line == prevLine {
			deltaChar -= prevChar
		}
		data = append(data, start.Line-prevLine, deltaChar, end.Character-start.Character, protocol.UInteger(t.typ), protocol.UInteger(t.mods))
		prevLine, prevChar = start.Line, start.Character
		lastEnd = t.offset + t.length
	}
	return data
}

type semanticCollector struct {
	ls     *zirricLangserver
	sf     *ast.SourceFile
	scope  typeScope
	tokens map[int]semanticToken
	// members caches what an import member resolves to, by module and name.
	members map[string]ast.Decl
}

func (c *semanticCollector) add(tok token.Token, typ string, mods int) {
	if tok.Source == nil || tok.Source.File != c.sf.Path || tok.Literal == "" || !utf8.ValidString(tok.Literal) {
		return
	}
	index := tokenTypeIndex(typ)
	if index < 0 {
		return
	}
	if _, taken := c.tokens[tok.Source.Offset]; taken {
		return
	}
	c.tokens[tok.Source.Offset] = semanticToken{offset: tok.Source.Offset, length: len(tok.Literal), typ: index, mods: mods}
}

func (c *semanticCollector) namespaces(ref []ast.Identifier) {
	for _, id := range ref {
		c.add(id.Token, "namespace", 0)
	}
}

func (c *semanticCollector) declaration(node ast.Node) {
	switch n := node.(type) {
	case *ast.DeclModule:
		c.add(n.Name.Token, "namespace", modDeclaration)
		c.namespaces(ast.StaticReference(n.Path))
	case ast.DeclModule:
		c.declaration(&n)
	case *ast.DeclImport:
		c.add(n.Alias.Token, "namespace", modDeclaration)
		c.namespaces(ast.StaticReference(n.ModuleName))
	case ast.DeclImport:
		c.declaration(&n)
	case ast.DeclImportMember, *ast.DeclImportMember:
		decl := node.(ast.Decl)
		if typ, mods, ok := c.classify(decl); ok {
			c.add(decl.DeclName().Token, typ, mods)
		}
	case ast.Decl:
		if _, isMember := n.(ast.DeclUnionMember); isMember {
			return
		}
		if _, isMember := n.(*ast.DeclUnionMember); isMember {
			return
		}
		if typ, mods, ok := c.classify(n); ok {
			c.add(n.DeclName().Token, typ, mods|modDeclaration)
		}
	}
}

func (c *semanticCollector) reference(node ast.Node) {
	switch n := node.(type) {
	case *ast.ExprIdentifier:
		if n.Symbol != nil && n.Symbol.Original() != nil && n.Symbol.Original().Decl != nil {
			if typ, mods, ok := c.classify(n.Symbol.Original().Decl); ok {
				c.add(n.Name.Token, typ, mods)
			}
			return
		}
		if _, ok := findImportDecl(c.sf, n.Name.Value); ok {
			c.add(n.Name.Token, "namespace", 0)
		}
	case *ast.ExprMemberAccess:
		target, ok := n.Target.(*ast.ExprIdentifier)
		if ok {
			if imp, isImport := findImportDecl(c.sf, target.Name.Value); isImport {
				c.add(target.Name.Token, "namespace", 0)
				if decl := c.importedMember(imp.ModuleName, n.Property.Value); decl != nil {
					if typ, mods, ok := c.classify(decl); ok {
						c.add(n.Property.Token, typ, mods)
					}
				}
				return
			}
		}
		c.add(n.Property.Token, "property", 0)
	case ast.TypeExprRef:
		c.typeReference(n.Reference)
	case *ast.TypeExprRef:
		c.typeReference(n.Reference)
	case *ast.DeclUnionMember:
		c.typeReference(n.Member)
	case ast.DeclUnionMember:
		c.typeReference(n.Member)
	case *ast.DeclAttrInstance:
		c.attributeReference(n.Reference)
	case ast.DeclAttrInstance:
		c.attributeReference(n.Reference)
	}
}

func (c *semanticCollector) typeReference(ref ast.StaticReference) {
	if len(ref) == 0 {
		return
	}
	c.namespaces(ref[:len(ref)-1])
	typ, mods := "type", 0
	if decl, _ := c.ls.resolveTypeReference(c.scope, referenceNames(ref)); decl != nil {
		if t, m, ok := c.classify(decl); ok {
			typ, mods = t, m
		}
	}
	if len(ref) == 1 {
		if sym, ok := c.scope.module.Decls.Resolve(ref.Name().Value); ok {
			if dim, ok := asImportMember(sym.Decl); ok && dim.ModuleName.URI() == "prelude" {
				mods |= modDefaultLibrary
			}
		}
	}
	c.add(ref.Name().Token, typ, mods)
}

func (c *semanticCollector) attributeReference(ref ast.StaticReference) {
	if len(ref) == 0 {
		return
	}
	c.namespaces(ref[:len(ref)-1])
	c.add(ref.Name().Token, "decorator", 0)
}

// importedMember resolves name in the module moduleName names, once per module and name.
func (c *semanticCollector) importedMember(moduleName ast.ModuleName, name string) ast.Decl {
	key := string(moduleName.URI()) + "#" + name
	if decl, ok := c.members[key]; ok {
		return decl
	}
	var decl ast.Decl
	if mod, _, ok := c.ls.loadImportedModule(&ast.DeclImport{ModuleName: moduleName}); ok {
		if sym, ok := mod.Decls.Resolve(name); ok && sym.Decl != nil {
			if _, isMember := asImportMember(sym.Decl); !isMember {
				decl = sym.Decl
			}
		}
	}
	c.members[key] = decl
	return decl
}

// classify names the token type of what decl declares.
func (c *semanticCollector) classify(decl ast.Decl) (string, int, bool) {
	switch d := decl.(type) {
	case *ast.DeclFunc, ast.DeclFunc, *ast.DeclExternFunc, ast.DeclExternFunc:
		return "function", 0, true
	case *ast.DeclData, ast.DeclData:
		return "struct", 0, true
	case *ast.DeclUnion, ast.DeclUnion:
		return "enum", 0, true
	case *ast.DeclExternType, ast.DeclExternType:
		return "class", 0, true
	case *ast.DeclAttr, ast.DeclAttr:
		return "decorator", 0, true
	case *ast.DeclConstant, ast.DeclConstant, *ast.DeclExternValue, ast.DeclExternValue:
		return "variable", modReadonly, true
	case *ast.DeclVariable, ast.DeclVariable, *ast.DeclForBinding, ast.DeclForBinding:
		return "variable", 0, true
	case *ast.DeclParameter, ast.DeclParameter:
		return "parameter", 0, true
	case *ast.DeclField, ast.DeclField:
		return "property", 0, true
	case *ast.DeclModule, ast.DeclModule, *ast.DeclImport, ast.DeclImport:
		return "namespace", 0, true
	case ast.DeclImportMember:
		return c.classifyImportMember(d)
	case *ast.DeclImportMember:
		return c.classifyImportMember(*d)
	}
	return "", 0, false
}

func (c *semanticCollector) classifyImportMember(dim ast.DeclImportMember) (string, int, bool) {
	decl := c.importedMember(dim.ModuleName, dim.Name.Value)
	if decl == nil {
		return "", 0, false
	}
	typ, mods, ok := c.classify(decl)
	if dim.ModuleName.URI() == "prelude" {
		mods |= modDefaultLibrary
	}
	return typ, mods, ok
}
