package ast

import (
	"fmt"

	"code.knabel.dev/zirric-lang/zirric/pkg/token"
)

var _ Decl = DeclField{}
var _ Overviewable = DeclField{}

type DeclField struct {
	Name       Identifier
	Parameters []DeclParameter
	TypeHint   TypeExpr

	Attributes AttributeChain

	Docs *Docs
}

// TokenLiteral implements Decl.
func (d DeclField) TokenLiteral() token.Token {
	return d.Name.Token
}

// declarationNode implements Decl.
func (DeclField) declarationNode() {}

// IsConstantMember implements DeclMember.
func (DeclField) IsConstantMember() bool {
	return false
}

func (e DeclField) DeclName() Identifier {
	return e.Name
}

// DeclOverview renders the field with its attributes before it, as a field is written on one line.
func (e DeclField) DeclOverview() string {
	attributes := ""
	for _, attribute := range e.Attributes {
		attributes += attribute.Overview() + " "
	}
	return attributes + e.signature()
}

func (e DeclField) signature() string {
	if len(e.Parameters) == 0 {
		if e.TypeHint != nil {
			return fmt.Sprintf("%s: %s", e.Name, e.TypeHint.TypeExpression())
		}
		return string(e.Name.Value)
	}
	result := fmt.Sprintf("%s(%s)", e.Name, formatParamList(e.Parameters))
	if e.TypeHint != nil {
		result += " -> " + e.TypeHint.TypeExpression()
	}
	return result
}

func (e DeclField) ExportScope() ExportScope {
	return ExportScopeInternal
}

func MakeDeclField(name Identifier, params []DeclParameter, attributes AttributeChain, typeHint TypeExpr) *DeclField {
	return &DeclField{
		Name:       name,
		Parameters: params,
		Attributes: attributes,
		TypeHint:   typeHint,
		Docs:       MakeDocs([]string{}),
	}
}

func (decl DeclField) ProvidedDocs() *Docs {
	return decl.Docs
}

// SetDocs implements Documentable.
func (decl *DeclField) SetDocs(docs *Docs) {
	decl.Docs = docs
}

// EnumerateChildNodes implements Decl.
func (f DeclField) EnumerateChildNodes(action func(child Node)) {
	if len(f.Attributes) > 0 {
		action(f.Attributes)
		f.Attributes.EnumerateChildNodes(action)
	}
	action(f.Name)
	for _, node := range f.Parameters {
		action(node)
		node.EnumerateChildNodes(action)
	}
	if f.TypeHint != nil {
		action(f.TypeHint)
		f.TypeHint.EnumerateChildNodes(action)
	}
}
