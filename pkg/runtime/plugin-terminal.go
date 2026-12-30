package runtime

import (
	"code.knabel.dev/zirric-lang/zirric/pkg/ast"
)

var _ ExternPlugin = &TerminalPlugin{}

// TerminalPlugin provides runtime bindings for the terminal module's extern declarations.
// The only one does nothing but give way, so terminal.next and terminal.write are switch points whatever terminal they are given (ZE-025).
type TerminalPlugin struct{}

func (*TerminalPlugin) Module() string { return "terminal" }

// Bind implements ExternPlugin.
func (*TerminalPlugin) Bind(ctx BindContext, module *ast.SymbolTable, decl *ast.Symbol) RuntimeValue {
	switch decl.Name {
	case "_yield":
		fn := MakeExternFunc(decl, func(_ VMCaller, _ []RuntimeValue) (RuntimeValue, error) {
			return Void{}, nil
		})
		fn.Switches = true
		return fn
	}
	return nil
}
