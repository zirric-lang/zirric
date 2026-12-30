package langsrv

import (
	"code.knabel.dev/zirric-lang/zirric/pkg/ast"
	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

const (
	methodTextDocumentPrepareTypeHierarchy = "textDocument/prepareTypeHierarchy"
	methodTypeHierarchySupertypes          = "typeHierarchy/supertypes"
	methodTypeHierarchySubtypes            = "typeHierarchy/subtypes"
)

type typeHierarchyItem struct {
	Name           string               `json:"name"`
	Kind           protocol.SymbolKind  `json:"kind"`
	Detail         *string              `json:"detail,omitempty"`
	URI            protocol.DocumentUri `json:"uri"`
	Range          protocol.Range       `json:"range"`
	SelectionRange protocol.Range       `json:"selectionRange"`
	// Data is where the item was first resolved from, for a declaration outside the workspace that cannot be resolved again at its own position.
	Data *typeHierarchyOrigin `json:"data,omitempty"`
}

type typeHierarchyOrigin struct {
	URI      protocol.DocumentUri `json:"uri"`
	Position protocol.Position    `json:"position"`
}

type typeHierarchyPrepareParams struct {
	protocol.TextDocumentPositionParams
}

type typeHierarchyItemParams struct {
	Item typeHierarchyItem `json:"item"`
}

func (ls *zirricLangserver) textDocumentPrepareTypeHierarchy(ctx *glsp.Context, params *typeHierarchyPrepareParams) ([]typeHierarchyItem, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in textDocumentPrepareTypeHierarchy: %v", r)
		}
	}()

	path, ok := ls.pathForURI(params.TextDocument.URI)
	if !ok {
		return nil, nil
	}
	decl, scope := ls.declAtPosition(path, params.Position)
	if !isHierarchyTypeDecl(decl) {
		return nil, nil
	}
	item, ok := ls.typeHierarchyItem(decl, scope.srcToPath)
	if !ok {
		return nil, nil
	}
	item.Data = &typeHierarchyOrigin{URI: params.TextDocument.URI, Position: params.Position}
	return []typeHierarchyItem{item}, nil
}

// typeHierarchySupertypes lists the unions in the workspace that name the item as a member.
func (ls *zirricLangserver) typeHierarchySupertypes(ctx *glsp.Context, params *typeHierarchyItemParams) ([]typeHierarchyItem, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in typeHierarchySupertypes: %v", r)
		}
	}()

	target := params.Item
	var supertypes []typeHierarchyItem
	for _, dir := range ls.collectModuleDirs(".") {
		mod, parseErrs, srcToPath, err := ls.parseModuleFiles(dir)
		if err != nil || moduleHasParseErrors(parseErrs) {
			continue
		}
		for _, sf := range mod.Files {
			if sf == nil {
				continue
			}
			scope := typeScope{module: mod, sf: sf, srcToPath: srcToPath}
			for _, decl := range fileDecls(mod, sf) {
				members, ok := unionMembers(decl)
				if !ok {
					continue
				}
				for _, member := range members {
					memberDecl, memberPaths := ls.resolveTypeReference(scope, referenceNames(member.Member))
					if memberDecl == nil {
						continue
					}
					loc := ls.locationForDeclWithPaths(memberDecl, memberPaths)
					if loc == nil || loc.URI != target.URI || loc.Range.Start != target.SelectionRange.Start {
						continue
					}
					if item, ok := ls.typeHierarchyItem(decl, srcToPath); ok {
						supertypes = append(supertypes, item)
					}
					break
				}
			}
		}
	}
	return supertypes, nil
}

// typeHierarchySubtypes lists the members of a union.
func (ls *zirricLangserver) typeHierarchySubtypes(ctx *glsp.Context, params *typeHierarchyItemParams) ([]typeHierarchyItem, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in typeHierarchySubtypes: %v", r)
		}
	}()

	decl, scope := ls.typeHierarchyDecl(params.Item)
	members, ok := unionMembers(decl)
	if !ok {
		return nil, nil
	}
	var subtypes []typeHierarchyItem
	for _, member := range members {
		memberDecl, memberPaths := ls.resolveTypeReference(scope, referenceNames(member.Member))
		if memberDecl == nil {
			continue
		}
		if item, ok := ls.typeHierarchyItem(memberDecl, memberPaths); ok {
			subtypes = append(subtypes, item)
		}
	}
	return subtypes, nil
}

// typeHierarchyDecl resolves an item back to its declaration: at its own position, or else where it was first resolved from.
func (ls *zirricLangserver) typeHierarchyDecl(item typeHierarchyItem) (ast.Decl, typeScope) {
	if path, ok := ls.pathForURI(item.URI); ok {
		if decl, scope := ls.declAtPosition(path, item.SelectionRange.Start); decl != nil {
			return decl, scope
		}
	}
	if item.Data != nil {
		if path, ok := ls.pathForURI(item.Data.URI); ok {
			return ls.declAtPosition(path, item.Data.Position)
		}
	}
	return nil, typeScope{}
}

func (ls *zirricLangserver) typeHierarchyItem(decl ast.Decl, srcToPath map[string]string) (typeHierarchyItem, bool) {
	item, ok := ls.callHierarchyItem(decl, srcToPath)
	if !ok {
		return typeHierarchyItem{}, false
	}
	kind := protocol.SymbolKindStruct
	switch decl.(type) {
	case *ast.DeclUnion, ast.DeclUnion:
		kind = protocol.SymbolKindEnum
	case *ast.DeclExternType, ast.DeclExternType:
		kind = protocol.SymbolKindClass
	}
	return typeHierarchyItem{
		Name:           item.Name,
		Kind:           kind,
		Detail:         item.Detail,
		URI:            item.URI,
		Range:          item.Range,
		SelectionRange: item.SelectionRange,
	}, true
}

func isHierarchyTypeDecl(decl ast.Decl) bool {
	switch decl.(type) {
	case *ast.DeclData, ast.DeclData, *ast.DeclUnion, ast.DeclUnion, *ast.DeclExternType, ast.DeclExternType:
		return true
	}
	return false
}

func unionMembers(decl ast.Decl) ([]*ast.DeclUnionMember, bool) {
	switch d := decl.(type) {
	case *ast.DeclUnion:
		return d.Members, true
	case ast.DeclUnion:
		return d.Members, true
	}
	return nil, false
}

func referenceNames(ref ast.StaticReference) []string {
	names := make([]string, len(ref))
	for i, id := range ref {
		names[i] = id.Value
	}
	return names
}
