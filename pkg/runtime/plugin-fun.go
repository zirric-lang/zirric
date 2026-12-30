package runtime

import (
	"fmt"

	"code.knabel.dev/zirric-lang/zirric/pkg/ast"
)

var _ ExternPlugin = &FunPlugin{}

// FunPlugin provides runtime bindings for the fun module's extern declarations.
// curry has to be native: how many arguments are left after the first is only known once the value is in hand, and Zirric cannot write a call whose argument count it does not know as it is written.
type FunPlugin struct{}

func (*FunPlugin) Module() string { return "fun" }

// Bind implements ExternPlugin.
func (*FunPlugin) Bind(ctx BindContext, module *ast.SymbolTable, decl *ast.Symbol) RuntimeValue {
	switch decl.Name {
	case "curry":
		return MakeExternFunc(decl, func(_ VMCaller, args []RuntimeValue) (RuntimeValue, error) {
			callee, ok := args[0].(CallableRuntimeValue)
			if !ok {
				return nil, fmt.Errorf("fun.curry needs something callable, got %s", TypeName(args[0]))
			}
			switch arity := callee.Arity(); {
			case arity < 1:
				return nil, fmt.Errorf("fun.curry needs a callable taking at least one argument, got %s", callee.Inspect())
			case arity == 1:
				// The one argument is the whole call, so there is no argument to peel off ahead of it: curry(f) is f.
				return callee, nil
			}
			return MakeNativeFunc("curry("+CallableName(callee)+")", 1, func(_ VMCaller, bound []RuntimeValue) (RuntimeValue, error) {
				return MakePartialFunc(callee, bound), nil
			}), nil
		})
	}
	return nil
}
