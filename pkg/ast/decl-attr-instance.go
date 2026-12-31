package ast

import (
	"strings"

	"code.knabel.dev/zirric-lang/zirric/pkg/token"
)

type DeclAttrInstance struct {
	Token     token.Token
	Reference StaticReference
	Arguments []Expr
}

// TokenLiteral implements Node
func (n DeclAttrInstance) TokenLiteral() token.Token {
	return n.Token
}

func MakeAttributeInstance(tok token.Token, ref StaticReference) *DeclAttrInstance {
	return &DeclAttrInstance{Token: tok, Reference: ref}
}

// Overview renders the attribute as written, as @Default("none").
func (n DeclAttrInstance) Overview() string {
	if len(n.Arguments) == 0 {
		return "@" + n.Reference.String() + "()"
	}
	arguments := make([]string, len(n.Arguments))
	for i, argument := range n.Arguments {
		arguments[i] = argument.Expression()
	}
	return "@" + n.Reference.String() + "(" + strings.Join(arguments, ", ") + ")"
}

func (n *DeclAttrInstance) AddArgument(arg Expr) {
	n.Arguments = append(n.Arguments, arg)
}

func (n DeclAttrInstance) EnumerateChildNodes(action func(child Node)) {
	action(n.Reference)
	n.Reference.EnumerateChildNodes(action)
	for _, argument := range n.Arguments {
		action(argument)
		argument.EnumerateChildNodes(action)
	}
}
