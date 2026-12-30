package langsrv

import (
	"path/filepath"
	"slices"
	"strings"

	"code.knabel.dev/zirric-lang/zirric/pkg/ast"
	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

// textDocumentImplementation goes from a union to its members, and from an attribute to every declaration in the workspace that applies it.
func (ls *zirricLangserver) textDocumentImplementation(
	ctx *glsp.Context,
	params *protocol.ImplementationParams,
) (any, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in textDocumentImplementation: %v", r)
		}
	}()

	path, ok := ls.pathForURI(params.TextDocument.URI)
	if !ok {
		return nil, nil
	}
	decl, scope := ls.declAtPosition(path, params.Position)

	var locations []protocol.Location
	switch d := decl.(type) {
	case *ast.DeclUnion:
		locations = ls.unionMemberLocations(d.Members, scope)
	case ast.DeclUnion:
		locations = ls.unionMemberLocations(d.Members, scope)
	case *ast.DeclAttr, ast.DeclAttr:
		locations = ls.attributeApplications(decl.DeclName().Value, scope)
	}
	if len(locations) == 0 {
		return nil, nil
	}
	return locations, nil
}

func (ls *zirricLangserver) unionMemberLocations(members []*ast.DeclUnionMember, scope typeScope) []protocol.Location {
	var locations []protocol.Location
	for _, member := range members {
		if member == nil || len(member.Member) == 0 {
			continue
		}
		ref := make([]string, len(member.Member))
		for i, id := range member.Member {
			ref[i] = id.Value
		}
		if loc := ls.locateTypeReference(scope, ref); loc != nil {
			locations = append(locations, *loc)
		}
	}
	return locations
}

// attributeApplications finds every declaration in the workspace carrying the attribute name declared in target.
func (ls *zirricLangserver) attributeApplications(name string, target typeScope) []protocol.Location {
	var locations []protocol.Location
	seen := make(map[refKey]bool)
	for _, dir := range ls.collectModuleDirs(".") {
		mod, parseErrs, srcToPath, err := ls.parseModuleFiles(dir)
		if err != nil || moduleHasParseErrors(parseErrs) {
			continue
		}
		for _, sf := range mod.Files {
			if sf == nil {
				continue
			}
			path := srcToPath[sf.Path]
			if path == "" {
				continue
			}
			walkASTNode(sf, func(node ast.Node) {
				attrs, declName, ok := attributedDecl(node)
				nameTok := declName.Token
				if !ok || nameTok.Source == nil || nameTok.Source.File != sf.Path {
					return
				}
				key := refKey{sf.Path, nameTok.Source.Offset}
				if seen[key] || !slices.ContainsFunc(attrs, func(attr *ast.DeclAttrInstance) bool {
					return attr != nil && ls.appliesAttribute(attr.Reference, name, target, sf, dir)
				}) {
					return
				}
				seen[key] = true
				text, err := ls.readSourceText(path)
				if err != nil {
					return
				}
				locations = append(locations, protocol.Location{
					URI:   ls.fileURI(path),
					Range: rangeForOffsets(text, nameTok.Source.Offset, nameTok.Source.Offset+len(nameTok.Literal)),
				})
			})
		}
	}
	slices.SortFunc(locations, func(a, b protocol.Location) int {
		if c := strings.Compare(string(a.URI), string(b.URI)); c != 0 {
			return c
		}
		if a.Range.Start.Line != b.Range.Start.Line {
			return int(a.Range.Start.Line) - int(b.Range.Start.Line)
		}
		return int(a.Range.Start.Character) - int(b.Range.Start.Character)
	})
	return locations
}

// appliesAttribute reports whether ref, written in sf of the module in dir, names the attribute name declared in target.
func (ls *zirricLangserver) appliesAttribute(ref ast.StaticReference, name string, target typeScope, sf *ast.SourceFile, dir string) bool {
	if len(ref) == 0 || ref.Name().Value != name {
		return false
	}
	if len(ref) > 1 {
		imp, ok := findImportDecl(sf, ref[len(ref)-2].Value)
		return ok && target.uris[imp.ModuleName.URI()]
	}
	sym, ok := sf.Decls.Resolve(name)
	if !ok || sym.Decl == nil {
		return false
	}
	if dim, ok := asImportMember(sym.Decl); ok {
		return target.uris[dim.ModuleName.URI()]
	}
	return target.dir != "" && filepath.Clean(dir) == filepath.Clean(target.dir)
}

// attributedDecl returns the attributes and name of a declaration that can carry attributes.
func attributedDecl(node ast.Node) (ast.AttributeChain, ast.Identifier, bool) {
	switch d := node.(type) {
	case *ast.DeclData:
		return d.Attributes, d.Name, true
	case ast.DeclData:
		return d.Attributes, d.Name, true
	case *ast.DeclFunc:
		return d.Attributes, d.Name, true
	case ast.DeclFunc:
		return d.Attributes, d.Name, true
	case *ast.DeclUnion:
		return d.Attributes, d.Name, true
	case ast.DeclUnion:
		return d.Attributes, d.Name, true
	case *ast.DeclAttr:
		return d.Attributes, d.Name, true
	case ast.DeclAttr:
		return d.Attributes, d.Name, true
	case *ast.DeclField:
		return d.Attributes, d.Name, true
	case ast.DeclField:
		return d.Attributes, d.Name, true
	case *ast.DeclConstant:
		return d.Attributes, d.Name, true
	case ast.DeclConstant:
		return d.Attributes, d.Name, true
	case *ast.DeclVariable:
		return d.Attributes, d.Name, true
	case ast.DeclVariable:
		return d.Attributes, d.Name, true
	case *ast.DeclModule:
		return d.Attributes, d.Name, true
	case ast.DeclModule:
		return d.Attributes, d.Name, true
	}
	return nil, ast.Identifier{}, false
}
