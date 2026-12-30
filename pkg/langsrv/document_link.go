package langsrv

import (
	"slices"
	"strings"

	"code.knabel.dev/zirric-lang/zirric/pkg/ast"
	"code.knabel.dev/zirric-lang/zirric/pkg/registry"
	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

// textDocumentDocumentLink links each import to its module, and each web address passed to an attribute, such as a Cavefile's `@cave.Git(…)`, to itself.
func (ls *zirricLangserver) textDocumentDocumentLink(
	ctx *glsp.Context,
	params *protocol.DocumentLinkParams,
) ([]protocol.DocumentLink, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in textDocumentDocumentLink: %v", r)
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
	module, _, _, err := ls.parseModuleFilesForPath(path)
	if err != nil {
		return nil, nil
	}
	sf := findSourceFile(module, string(registry.JoinModuleURI("", path)))
	if sf == nil {
		return nil, nil
	}

	var links []protocol.DocumentLink
	seen := make(map[int]bool)
	walkASTNode(sf, func(node ast.Node) {
		switch n := node.(type) {
		case *ast.DeclImport:
			links = ls.appendImportLink(links, seen, sf, text, n)
		case ast.DeclImport:
			links = ls.appendImportLink(links, seen, sf, text, &n)
		case *ast.DeclAttrInstance:
			links = appendAttributeURLLinks(links, seen, sf, text, n.Arguments)
		case ast.DeclAttrInstance:
			links = appendAttributeURLLinks(links, seen, sf, text, n.Arguments)
		}
	})
	slices.SortFunc(links, func(a, b protocol.DocumentLink) int {
		if a.Range.Start.Line != b.Range.Start.Line {
			return int(a.Range.Start.Line) - int(b.Range.Start.Line)
		}
		return int(a.Range.Start.Character) - int(b.Range.Start.Character)
	})
	return links, nil
}

func (ls *zirricLangserver) appendImportLink(links []protocol.DocumentLink, seen map[int]bool, sf *ast.SourceFile, text string, imp *ast.DeclImport) []protocol.DocumentLink {
	ref := ast.StaticReference(imp.ModuleName)
	if len(ref) == 0 {
		return links
	}
	first, last := ref[0].Token, ref[len(ref)-1].Token
	if first.Source == nil || last.Source == nil || first.Source.File != sf.Path || seen[first.Source.Offset] {
		return links
	}
	seen[first.Source.Offset] = true
	mod, srcToPath, ok := ls.loadImportedModule(imp)
	if !ok {
		return links
	}
	target, ok := moduleEntryFile(mod, srcToPath)
	if !ok {
		return links
	}
	uri := ls.fileURI(target)
	tooltip := "Open module " + ref.String()
	return append(links, protocol.DocumentLink{
		Range:   rangeForOffsets(text, first.Source.Offset, last.Source.Offset+len(last.Literal)),
		Target:  &uri,
		Tooltip: &tooltip,
	})
}

// moduleEntryFile is the file an import opens: the module's documentation when it has some, otherwise its first file.
func moduleEntryFile(mod *ast.ContextModule, srcToPath map[string]string) (string, bool) {
	var paths []string
	for _, sf := range mod.Files {
		if path, ok := srcToPath[sf.Path]; ok {
			if strings.HasSuffix(path, "module-docs.zirr") {
				return path, true
			}
			paths = append(paths, path)
		}
	}
	if len(paths) == 0 {
		return "", false
	}
	slices.Sort(paths)
	return paths[0], true
}

func appendAttributeURLLinks(links []protocol.DocumentLink, seen map[int]bool, sf *ast.SourceFile, text string, args []ast.Expr) []protocol.DocumentLink {
	for _, arg := range args {
		var str *ast.ExprString
		switch s := arg.(type) {
		case *ast.ExprString:
			str = s
		case ast.ExprString:
			str = &s
		default:
			continue
		}
		if !strings.HasPrefix(str.Literal, "https://") && !strings.HasPrefix(str.Literal, "http://") {
			continue
		}
		tok := str.Token
		if tok.Source == nil || tok.Source.File != sf.Path || seen[tok.Source.Offset] {
			continue
		}
		seen[tok.Source.Offset] = true
		// The link covers the address between the quotes, found in the text since the token's own extent leaves out its quotes.
		start := strings.Index(text[tok.Source.Offset:], str.Literal)
		if start < 0 {
			continue
		}
		start += tok.Source.Offset
		target := protocol.DocumentUri(str.Literal)
		links = append(links, protocol.DocumentLink{
			Range:  rangeForOffsets(text, start, start+len(str.Literal)),
			Target: &target,
		})
	}
	return links
}
