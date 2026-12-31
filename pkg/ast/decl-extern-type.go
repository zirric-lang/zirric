package ast

import (
	"fmt"
	"strings"

	"code.knabel.dev/zirric-lang/zirric/pkg/token"
)

var _ Decl = DeclExternType{}
var _ Overviewable = DeclExternType{}

type DeclExternType struct {
	Token      token.Token
	Name       Identifier
	Fields     []DeclField
	Attributes AttributeChain

	Docs *Docs
}

// TokenLiteral implements Decl.
func (d DeclExternType) TokenLiteral() token.Token {
	return d.Token
}

// declarationNode implements Decl.
func (DeclExternType) declarationNode() {}

// statementNode implements StatementDeclaration.
func (DeclExternType) statementNode() {}

func (e DeclExternType) DeclName() Identifier {
	return e.Name
}

func (e DeclExternType) DeclOverview() string {
	if len(e.Fields) == 0 {
		return fmt.Sprintf("extern type %s", e.Name)
	}
	fieldLines := make([]string, 0)
	for _, field := range e.Fields {
		fieldLines = append(fieldLines, "\t"+field.DeclOverview())
	}
	return fmt.Sprintf("extern type %s {\n%s\n}", e.Name, strings.Join(fieldLines, "\n"))
}

func (e DeclExternType) ExportScope() ExportScope {
	if e.Name.Value[0] == '_' {
		return ExportScopeInternal
	}
	return ExportScopePublic
}

func MakeDeclExternType(tok token.Token, name Identifier) *DeclExternType {
	return &DeclExternType{
		Token:  tok,
		Name:   name,
		Fields: []DeclField{},
		Docs:   nil,
	}
}

func (e *DeclExternType) AddField(decl DeclField) {
	e.Fields = append(e.Fields, decl)
}

func (decl DeclExternType) ProvidedDocs() *Docs {
	return decl.Docs
}

// SetDocs implements Documentable.
func (decl *DeclExternType) SetDocs(docs *Docs) {
	decl.Docs = docs
}

// EnumerateChildNodes implements Decl.
func (n DeclExternType) EnumerateChildNodes(action func(child Node)) {
	action(n.Name)
	if len(n.Attributes) > 0 {
		action(n.Attributes)
		n.Attributes.EnumerateChildNodes(action)
	}
	for _, node := range n.Fields {
		action(node)
		node.EnumerateChildNodes(action)
	}
}
